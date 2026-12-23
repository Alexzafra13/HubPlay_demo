package hubtv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hubplay/internal/clock"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/event"
)

// Content: qué entra en un canal. Vacío = toda la biblioteca. Los
// filtros se suman (una película entra si cumple alguno) y Exclude manda.
type Content struct {
	LibraryIDs    []string `json:"library_ids,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	CollectionIDs []string `json:"collection_ids,omitempty"`
	SeriesIDs     []string `json:"series_ids,omitempty"`
	ItemIDs       []string `json:"item_ids,omitempty"`
	ExcludeIDs    []string `json:"exclude_ids,omitempty"`
	// MaxContentRating: tope de edad ("7", "12", "TP"…), para infantil.
	MaxContentRating string `json:"max_content_rating,omitempty"`
}

// Channel: un canal de HubPlay TV.
type Channel struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Number   int     `json:"number"`
	Color    string  `json:"color"`
	Template string  `json:"template"`
	Content  Content `json:"content"`
	Options  Options `json:"options"`
	Enabled  bool    `json:"enabled"`
}

// CatalogSource arma el catálogo de un canal desde la biblioteca.
type CatalogSource interface {
	Catalog(ctx context.Context, c Content) (Catalog, error)
	// Available: de esos programas, los que siguen teniendo su fichero, y
	// la biblioteca de cada uno.
	Available(ctx context.Context, itemIDs []string) (map[string]string, error)
}

// CanSee: si quien mira tiene acceso a esa biblioteca; nil = a todas.
type CanSee func(libraryID string) bool

// Service: canales y su parrilla. Genera cada día la primera vez que se
// pide y lo guarda; no tiene nada en marcha.
type Service struct {
	repo    *db.HubTVRepository
	catalog CatalogSource
	clock   clock.Clock
	loc     *time.Location
	logger  *slog.Logger
}

func NewService(repo *db.HubTVRepository, catalog CatalogSource, clk clock.Clock, loc *time.Location, logger *slog.Logger) *Service {
	return &Service{repo: repo, catalog: catalog, clock: clk, loc: loc, logger: logger.With("module", "hubtv")}
}

// maxChain: días seguidos que se generan de golpe para enlazar con el
// último guardado (estado de series y películas). Con más hueco se
// empieza de cero: nadie miró el canal en más de una semana.
const maxChain = 7

func validate(c *Channel) error {
	fields := map[string]string{}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		fields["name"] = "required"
	}
	if _, ok := TemplateBlocks(c.Template); !ok {
		fields["template"] = "unknown"
	}
	if c.Options.NoRepeatDays < 0 || c.Options.NoRepeatDays > 90 {
		fields["options.no_repeat_days"] = "0-90"
	}
	if len(fields) > 0 {
		return domain.NewValidation(fields)
	}
	return nil
}

func (s *Service) List(ctx context.Context) ([]Channel, error) {
	rows, err := s.repo.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Channel, 0, len(rows))
	for _, r := range rows {
		c, err := fromRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, id string) (Channel, error) {
	r, err := s.repo.GetChannel(ctx, id)
	if err != nil {
		return Channel{}, err
	}
	if r == nil {
		return Channel{}, domain.NewNotFound("hubtv channel")
	}
	return fromRow(*r)
}

func (s *Service) Create(ctx context.Context, c Channel) (Channel, error) {
	if err := validate(&c); err != nil {
		return Channel{}, err
	}
	c.ID = uuid.NewString()
	row, err := toRow(c)
	if err != nil {
		return Channel{}, err
	}
	if err := s.repo.CreateChannel(ctx, row); err != nil {
		return Channel{}, err
	}
	return c, nil
}

// Update rehace los días que no han empezado; el de hoy se queda.
func (s *Service) Update(ctx context.Context, c Channel) (Channel, error) {
	if err := validate(&c); err != nil {
		return Channel{}, err
	}
	row, err := toRow(c)
	if err != nil {
		return Channel{}, err
	}
	ok, err := s.repo.UpdateChannel(ctx, row)
	if err != nil {
		return Channel{}, err
	}
	if !ok {
		return Channel{}, domain.NewNotFound("hubtv channel")
	}
	if err := s.repo.DeleteDaysAfter(ctx, c.ID, s.today().Format(time.DateOnly)); err != nil {
		return Channel{}, err
	}
	return c, nil
}

// Listen: al saberse dónde empiezan los créditos de más películas, los días
// que no han empezado se rehacen con lo que duran ahora. Devuelve la baja.
func (s *Service) Listen(ctx context.Context, bus *event.Bus) func() {
	return bus.Subscribe(event.MovieCreditsFound, func(event.Event) {
		if err := s.rebuildUpcoming(ctx); err != nil {
			s.logger.Warn("rebuild upcoming days", "error", err)
		}
	})
}

func (s *Service) rebuildUpcoming(ctx context.Context) error {
	rows, err := s.repo.ListChannels(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.repo.DeleteDaysAfter(ctx, r.ID, s.today().Format(time.DateOnly)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	ok, err := s.repo.DeleteChannel(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return domain.NewNotFound("hubtv channel")
	}
	return nil
}

// Guide: la parrilla de los días que tocan [from, to] (los genera si
// hace falta).
func (s *Service) Guide(ctx context.Context, id string, from, to time.Time, can CanSee) ([]Slot, error) {
	ch, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	days, err := s.days(ctx, ch, midnight(from.In(s.loc)), midnight(to.In(s.loc)), can)
	if err != nil {
		return nil, err
	}
	var out []Slot
	for _, d := range days {
		for _, sl := range d.Slots {
			if sl.End.After(from) && sl.Start.Before(to) {
				out = append(out, sl)
			}
		}
	}
	return out, nil
}

// Now: qué echa el canal ahora, por dónde va y lo siguiente.
func (s *Service) Now(ctx context.Context, id string, can CanSee) (now Slot, offset time.Duration, next Slot, err error) {
	ch, err := s.Get(ctx, id)
	if err != nil {
		return Slot{}, 0, Slot{}, err
	}
	t := s.clock.Now().In(s.loc)
	today := midnight(t)
	// Ayer también: lo que empezó anoche puede seguir.
	days, err := s.days(ctx, ch, today.AddDate(0, 0, -1), today.AddDate(0, 0, 1), can)
	if err != nil {
		return Slot{}, 0, Slot{}, err
	}
	now, offset, next, ok := Locate(days, t)
	if !ok {
		return Slot{}, 0, Slot{}, domain.NewNotFound("hubtv slot")
	}
	return now, offset, next, nil
}

// Preview: la semana que saldría con esa configuración, sin guardar nada.
func (s *Service) Preview(ctx context.Context, c Channel, from time.Time, n int) ([]Day, error) {
	if err := validate(&c); err != nil {
		return nil, err
	}
	cat, err := s.catalog.Catalog(ctx, c.Content)
	if err != nil {
		return nil, err
	}
	blocks, _ := TemplateBlocks(c.Template)
	date := midnight(from.In(s.loc))
	var out []Day
	start, state := date, State{}
	for i := range n {
		d := Generate("preview:"+c.Name, date.AddDate(0, 0, i), start, blocks, c.Options, cat, state)
		out = append(out, d)
		start, state = d.End(), d.State
	}
	return out, nil
}

// days: los días [from, to] del canal; genera y guarda los que falten,
// enlazando con el último guardado. Lo que ya no se puede emitir se
// repone, y lo que quien mira no puede ver queda como hueco.
func (s *Service) days(ctx context.Context, ch Channel, from, to time.Time, can CanSee) ([]Day, error) {
	stored, err := s.repo.Days(ctx, ch.ID, from.Format(time.DateOnly), to.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	have := map[string]Day{}
	for _, r := range stored {
		var d Day
		if err := json.Unmarshal([]byte(r.PlanJSON), &d); err != nil {
			return nil, fmt.Errorf("hubtv day %s: %w", r.Day, err)
		}
		have[r.Day] = d
	}
	var cat *Catalog
	var out []Day
	for date := from; !date.After(to); date = date.AddDate(0, 0, 1) {
		key := date.Format(time.DateOnly)
		if d, ok := have[key]; ok {
			out = append(out, d)
			continue
		}
		if cat == nil {
			c, err := s.catalog.Catalog(ctx, ch.Content)
			if err != nil {
				return nil, err
			}
			cat = &c
		}
		d, err := s.generate(ctx, ch, date, *cat, have)
		if err != nil {
			return nil, err
		}
		have[key] = d
		out = append(out, d)
	}
	if err := s.repair(ctx, ch, out, cat); err != nil {
		return nil, err
	}
	if can != nil {
		for i := range out {
			out[i] = Hide(out[i], func(sl Slot) bool { return !can(sl.LibraryID) })
		}
	}
	if ch.Options.OnTheHour {
		blocks, _ := TemplateBlocks(ch.Template)
		for _, d := range out {
			for i := range d.Slots {
				d.Slots[i].Session = sessionAt(blocks, d.Slots[i], s.loc)
			}
		}
	}
	return out, nil
}

// repair repone en days los programas por emitir cuyo fichero ya no está y
// anota la biblioteca de cada uno. cat: el catálogo si ya se pidió.
func (s *Service) repair(ctx context.Context, ch Channel, days []Day, cat *Catalog) error {
	libs, err := s.available(ctx, days)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	gone := func(sl Slot) bool {
		_, ok := libs[sl.ItemID]
		return sl.Kind != KindFiller && !ok && sl.End.After(now)
	}
	repaired := false
	for i, d := range days {
		if !slices.ContainsFunc(d.Slots, gone) {
			continue
		}
		if cat == nil {
			c, err := s.catalog.Catalog(ctx, ch.Content)
			if err != nil {
				return err
			}
			cat = &c
		}
		date, err := time.ParseInLocation(time.DateOnly, d.Date, s.loc)
		if err != nil {
			return fmt.Errorf("hubtv day %s: %w", d.Date, err)
		}
		blocks, _ := TemplateBlocks(ch.Template)
		days[i] = Repair(ch.ID, date, d, blocks, ch.Options, *cat, gone)
		repaired = true
		// Sin nada que poner puede ser un disco sin montar: el día se deja
		// como estaba, por si vuelve.
		if len(cat.Movies)+len(cat.Series) == 0 {
			continue
		}
		b, err := json.Marshal(days[i])
		if err != nil {
			return err
		}
		if err := s.repo.UpdateDay(ctx, ch.ID, db.HubTVDayRow{Day: d.Date, PlanJSON: string(b)}); err != nil {
			return err
		}
		s.logger.Info("hubtv day repaired", "channel", ch.Name, "day", d.Date)
	}
	if repaired {
		if libs, err = s.available(ctx, days); err != nil {
			return err
		}
	}
	for _, d := range days {
		for i := range d.Slots {
			d.Slots[i].LibraryID = libs[d.Slots[i].ItemID]
		}
	}
	return nil
}

func (s *Service) available(ctx context.Context, days []Day) (map[string]string, error) {
	var ids []string
	for _, d := range days {
		for _, sl := range d.Slots {
			if sl.ItemID != "" {
				ids = append(ids, sl.ItemID)
			}
		}
	}
	return s.catalog.Available(ctx, ids)
}

// generate: el día `date`, siguiendo al anterior (guardado o recién
// generado). Si el último guardado queda lejos, empieza de cero.
func (s *Service) generate(ctx context.Context, ch Channel, date time.Time, cat Catalog, have map[string]Day) (Day, error) {
	blocks, _ := TemplateBlocks(ch.Template)
	opts := ch.Options

	var prev *Day
	if d, ok := have[date.AddDate(0, 0, -1).Format(time.DateOnly)]; ok {
		prev = &d
	} else {
		last, err := s.repo.LastDayBefore(ctx, ch.ID, date.Format(time.DateOnly))
		if err != nil {
			return Day{}, err
		}
		if last != nil {
			lastDate, err := time.ParseInLocation(time.DateOnly, last.Day, s.loc)
			if err == nil && date.Sub(lastDate) <= maxChain*24*time.Hour {
				var d Day
				if err := json.Unmarshal([]byte(last.PlanJSON), &d); err != nil {
					return Day{}, fmt.Errorf("hubtv day %s: %w", last.Day, err)
				}
				// Rellenar los días entre medias para no perder el estado.
				for gap := lastDate.AddDate(0, 0, 1); gap.Before(date); gap = gap.AddDate(0, 0, 1) {
					d = Generate(ch.ID, gap, d.End(), blocks, opts, cat, d.State)
					if err := s.put(ctx, ch.ID, d); err != nil {
						return Day{}, err
					}
				}
				prev = &d
			}
		}
	}

	start, state := date, State{}
	if prev != nil {
		start, state = prev.End(), prev.State
	}
	d := Generate(ch.ID, date, start, blocks, opts, cat, state)
	if err := s.put(ctx, ch.ID, d); err != nil {
		return Day{}, err
	}
	// Lo de antes de ayer ya no hace falta (el estado viaja en cada día).
	if err := s.repo.PruneDaysBefore(ctx, s.today().AddDate(0, 0, -2).Format(time.DateOnly)); err != nil {
		s.logger.Warn("prune hubtv days", "error", err)
	}
	s.logger.Info("hubtv day generated", "channel", ch.Name, "day", d.Date, "slots", len(d.Slots))
	return d, nil
}

// put guarda el día. Sin ningún programa (el canal se creó antes que el
// contenido, o el disco no estaba montado) no se guarda: se rehace en la
// siguiente petición y el canal arranca en cuanto hay algo que poner.
func (s *Service) put(ctx context.Context, channelID string, d Day) error {
	if !slices.ContainsFunc(d.Slots, func(sl Slot) bool { return sl.Kind != KindFiller }) {
		return nil
	}
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.repo.PutDay(ctx, channelID, db.HubTVDayRow{Day: d.Date, PlanJSON: string(b)})
}

func (s *Service) today() time.Time { return midnight(s.clock.Now().In(s.loc)) }

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func toRow(c Channel) (db.HubTVChannelRow, error) {
	content, err := json.Marshal(c.Content)
	if err != nil {
		return db.HubTVChannelRow{}, err
	}
	opts, err := json.Marshal(c.Options)
	if err != nil {
		return db.HubTVChannelRow{}, err
	}
	return db.HubTVChannelRow{ID: c.ID, Name: c.Name, Number: c.Number, Color: c.Color, Template: c.Template,
		ContentJSON: string(content), OptionsJSON: string(opts), Enabled: c.Enabled}, nil
}

func fromRow(r db.HubTVChannelRow) (Channel, error) {
	c := Channel{ID: r.ID, Name: r.Name, Number: r.Number, Color: r.Color, Template: r.Template, Enabled: r.Enabled}
	// Los canales de cine creados antes de estos ajustes también los tienen.
	c.Options.Trailers = r.Template == TemplateCinema
	c.Options.LongBreak = r.Template == TemplateCinema
	if err := json.Unmarshal([]byte(r.ContentJSON), &c.Content); err != nil {
		return Channel{}, fmt.Errorf("hubtv channel %s content: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(r.OptionsJSON), &c.Options); err != nil {
		return Channel{}, fmt.Errorf("hubtv channel %s options: %w", r.ID, err)
	}
	return c, nil
}
