package iptv

// Varias listas públicas del mismo país a la vez (TDTChannels, Pluto TV y
// Samsung TV Plus): en qué orden salen, con qué números y qué canales se
// repiten entre ellas.

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// SortLiveTVLibraries pone primero la lista principal del país, luego las
// propias y al final las públicas de complemento; a igualdad, como venían.
// Las bibliotecas que no son de TV no se mueven de su sitio.
func SortLiveTVLibraries(libs []*librarymodel.Library) {
	place := func(lib *librarymodel.Library) int {
		list := findPublicList(lib.M3UURL)
		switch {
		case !list.siblings:
			return 1
		case list.rank == 0:
			return 0
		}
		return 1 + list.rank
	}
	var at []int
	var tv []*librarymodel.Library
	for i, lib := range libs {
		if lib.ContentType == "livetv" {
			at = append(at, i)
			tv = append(tv, lib)
		}
	}
	slices.SortStableFunc(tv, func(a, b *librarymodel.Library) int { return cmp.Compare(place(a), place(b)) })
	for i, lib := range tv {
		libs[at[i]] = lib
	}
}

// number lleva n al tramo de la lista. Lo que ya está en él no cambia.
func (s PublicSource) number(n int) int {
	if n < s.FirstNumber {
		return n + s.FirstNumber
	}
	return n
}

// numberChannels pone los números de la lista a los canales recién
// importados. Va en el propio canal y no como orden del admin: así se rehace
// en cada actualización y el orden que ponga el admin sigue mandando.
func (s PublicSource) numberChannels(channels []*iptvmodel.Channel) {
	if preset, ok := findChannelOrderPreset(s.OrderPreset); ok {
		entries, _ := planPresetOrder(preset, channels)
		position := make(map[string]int, len(entries))
		for _, e := range entries {
			position[e.ChannelID] = e.Position
		}
		for _, ch := range channels {
			ch.Number = position[ch.ID]
		}
	}
	if s.FirstNumber == 0 {
		return
	}
	// Pluto TV da el mismo número a dos canales: el segundo pasa al
	// siguiente que no use nadie.
	used := make(map[int]bool, len(channels))
	var clashing []*iptvmodel.Channel
	for _, ch := range channels {
		ch.Number = s.number(ch.Number)
		if used[ch.Number] {
			clashing = append(clashing, ch)
		}
		used[ch.Number] = true
	}
	for _, ch := range clashing {
		for used[ch.Number] {
			ch.Number++
		}
		used[ch.Number] = true
	}
}

// inListRange lleva al tramo de su lista los canales ya ordenados: al
// ordenar a mano las posiciones vuelven a empezar en el 1.
func (c *ChannelOrderOps) inListRange(ctx context.Context, libraryID string, channels []*iptvmodel.Channel) ([]*iptvmodel.Channel, error) {
	lib, err := c.libraries.GetByID(ctx, libraryID)
	if err != nil {
		return nil, fmt.Errorf("get library: %w", err)
	}
	source := findPublicList(lib.M3UURL).source
	out := make([]*iptvmodel.Channel, len(channels))
	for i, ch := range channels {
		cp := *ch
		cp.Number = source.number(ch.Number)
		out[i] = &cp
	}
	return out, nil
}

// WithoutRepeated quita de channels, los de una biblioteca, los que el
// usuario ya tiene en otra lista pública del mismo país que va antes. Se
// calcula al leer: si esa lista se quita, su canal falla o el admin lo
// oculta, el repetido vuelve a salir. Sus favoritos no se quitan nunca.
func (s *Service) WithoutRepeated(ctx context.Context, libraryID, userID string, canSee func(libraryID string) bool, channels []*iptvmodel.Channel) ([]*iptvmodel.Channel, error) {
	lib, err := s.libraries.GetByID(ctx, libraryID)
	if err != nil {
		return nil, fmt.Errorf("get library: %w", err)
	}
	own := findPublicList(lib.M3UURL)
	if own.rank == 0 {
		return channels, nil
	}
	libs, err := s.libraries.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	taken := make(map[string]bool)
	for _, other := range libs {
		list := findPublicList(other.M3UURL)
		if list.country != own.country || list.rank >= own.rank || other.Disabled || !canSee(other.ID) {
			continue
		}
		// Sin usuario: lo que él oculte en la otra lista no debe hacer que
		// aparezca aquí el mismo canal.
		visible, err := s.GetChannelsForUser(ctx, other.ID, "", true)
		if err != nil {
			return nil, err
		}
		for _, ch := range visible {
			taken[normalizeMatchKey(ch.Name)] = true
		}
	}
	delete(taken, "") // nombres sin letras ni números: no dicen qué canal es
	if len(taken) == 0 {
		return channels, nil
	}
	favorites, err := s.ListFavoriteIDs(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list favorites: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(channels), func(ch *iptvmodel.Channel) bool {
		return taken[normalizeMatchKey(ch.Name)] && !slices.Contains(favorites, ch.ID)
	}), nil
}
