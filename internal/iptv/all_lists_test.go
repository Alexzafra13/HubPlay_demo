package iptv

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
)

// allNames da los canales de todas las listas tal como los ve el usuario u.
func allNames(t *testing.T, svc *Service, canSee func(string) bool) []string {
	t.Helper()
	channels, err := svc.GetAllChannelsForUser(context.Background(), "u", canSee, false)
	if err != nil {
		t.Fatal(err)
	}
	return numbered(channels)
}

func numbered(channels []*iptvmodel.Channel) []string {
	out := []string{}
	for _, ch := range channels {
		out = append(out, fmt.Sprintf("%d %s", ch.Number, ch.Name))
	}
	return out
}

func ids(t *testing.T, repos *db.Repositories, channels ...[2]string) []string {
	t.Helper()
	out := make([]string, len(channels))
	for i, c := range channels {
		out[i] = channelID(t, repos, c[0], c[1])
	}
	return out
}

// mixed son todos los canales sin repetidos, mezclando las tres listas.
func mixed(t *testing.T, repos *db.Repositories) []string {
	t.Helper()
	return ids(t, repos,
		[2]string{"plutotv", "Bob Esponja"}, [2]string{"tdtchannels", "La 1"}, [2]string{"samsungtvplus", "RTVE La Promesa"},
		[2]string{"tdtchannels", "24h"}, [2]string{"plutotv", "NCIS"}, [2]string{"tdtchannels", "La 2"},
		[2]string{"tdtchannels", "Real Madrid TV"}, [2]string{"tdtchannels", "BOM Cine"}, [2]string{"plutotv", "El Comisario"},
		[2]string{"plutotv", "Embrujadas"}, [2]string{"plutotv", "Al salir de clase"})
}

var mixedNames = []string{
	"1 Bob Esponja", "2 La 1", "3 RTVE La Promesa", "4 24h", "5 NCIS", "6 La 2",
	"7 Real Madrid TV", "8 BOM Cine", "9 El Comisario", "10 Embrujadas", "11 Al salir de clase",
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAllLists_SinOrdenar_UnaDetrasDeOtra(t *testing.T) {
	svc, repos := spanishLineup(t)
	wantLineup(t, "todas", allNames(t, svc, everything),
		"1 La 1", "2 La 2", "8 24h", "26 Real Madrid TV", "27 BOM Cine",
		"1010 El Comisario", "1011 NCIS", "1012 Embrujadas", "1149 Al salir de clase", "1353 Bob Esponja",
		"4235 RTVE La Promesa")
	wantLineup(t, "solo Samsung", allNames(t, svc, func(id string) bool { return id == "samsungtvplus" }),
		"4235 RTVE La Promesa", "4637 Real Madrid TV", "4803 Bob Esponja")

	for _, id := range []string{"tdtchannels", "plutotv"} {
		lib, err := repos.Libraries.GetByID(context.Background(), id)
		must(t, err)
		lib.Disabled = true
		must(t, repos.Libraries.Update(context.Background(), lib))
	}
	wantLineup(t, "las otras dos desactivadas", allNames(t, svc, everything),
		"4235 RTVE La Promesa", "4637 Real Madrid TV", "4803 Bob Esponja")
}

func TestAllLists_OrdenDelUsuario(t *testing.T) {
	ctx := context.Background()
	svc, repos := spanishLineup(t)
	order := mixed(t, repos)
	must(t, svc.ReplaceChannelOrder(ctx, "u", order, map[string]bool{order[4]: true}))
	wantLineup(t, "mezcladas y NCIS oculto", allNames(t, svc, everything), append(append([]string{}, mixedNames[:4]...), mixedNames[5:]...)...)

	// Volver a mostrarlo no lo mueve.
	must(t, svc.SetChannelVisibility(ctx, "u", order[4], false))
	wantLineup(t, "mostrado otra vez", allNames(t, svc, everything), mixedNames...)

	// Ordenar luego solo la TDT mueve sus canales y ninguno más.
	must(t, svc.ReplaceChannelOrder(ctx, "u", ids(t, repos,
		[2]string{"tdtchannels", "BOM Cine"}, [2]string{"tdtchannels", "Real Madrid TV"}, [2]string{"tdtchannels", "La 2"},
		[2]string{"tdtchannels", "24h"}, [2]string{"tdtchannels", "La 1"}), nil))
	wantLineup(t, "TDT al revés", allNames(t, svc, everything),
		"1 Bob Esponja", "2 BOM Cine", "3 RTVE La Promesa", "4 Real Madrid TV", "5 NCIS", "6 La 2",
		"7 24h", "8 La 1", "9 El Comisario", "10 Embrujadas", "11 Al salir de clase")

	must(t, svc.ResetChannelOrder(ctx, "u"))
	wantLineup(t, "restaurado", allNames(t, svc, everything)[:2], "1 La 1", "2 La 2")
}

// Ocultar un canal y volver a mostrarlo lo dejaba en el número de la lista
// M3U, no en el que le había puesto el admin.
func TestSetChannelVisibility_NoMueveElCanal(t *testing.T) {
	ctx := context.Background()
	svc, repos := spanishLineup(t)
	must(t, svc.ReplaceLibraryChannelOrder(ctx, "samsungtvplus", ids(t, repos,
		[2]string{"samsungtvplus", "Bob Esponja"}, [2]string{"samsungtvplus", "RTVE La Promesa"}, [2]string{"samsungtvplus", "Real Madrid TV"}), nil))
	only := func(id string) bool { return id == "samsungtvplus" }
	want := lineup(t, svc, "samsungtvplus", only)
	id := channelID(t, repos, "samsungtvplus", "Bob Esponja")
	must(t, svc.SetChannelVisibility(ctx, "u", id, true))
	must(t, svc.SetChannelVisibility(ctx, "u", id, false))
	wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", only), want...)
}

func TestAllLists_OrdenDelAdmin(t *testing.T) {
	ctx := context.Background()
	svc, repos := spanishLineup(t)
	// El usuario ya tenía la TDT a su gusto.
	must(t, svc.ReplaceChannelOrder(ctx, "u", ids(t, repos,
		[2]string{"tdtchannels", "24h"}, [2]string{"tdtchannels", "La 1"}, [2]string{"tdtchannels", "La 2"},
		[2]string{"tdtchannels", "Real Madrid TV"}, [2]string{"tdtchannels", "BOM Cine"}), nil))
	// Un repetido oculto por el admin sigue saliéndole, para no perder que lo está.
	repeated := channelID(t, repos, "samsungtvplus", "Bob Esponja")
	must(t, svc.SetLibraryChannelVisibility(ctx, "samsungtvplus", repeated, true))
	channels, hidden, err := svc.GetAllChannelsForAdmin(ctx)
	must(t, err)
	if len(channels) != 12 || channels[11].ID != repeated || !hidden[repeated] {
		t.Errorf("el admin ordena %q, ocultos %v", numbered(channels), hidden)
	}

	must(t, svc.ReplaceAllChannelsOrder(ctx, append(mixed(t, repos), repeated), hidden))
	wantLineup(t, "su TDT, en los huecos de la TDT", allNames(t, svc, everything),
		"1 Bob Esponja", "2 24h", "3 RTVE La Promesa", "4 La 1", "5 NCIS", "6 La 2",
		"7 Real Madrid TV", "8 BOM Cine", "9 El Comisario", "10 Embrujadas", "11 Al salir de clase")
	must(t, svc.ResetChannelOrder(ctx, "u"))
	wantLineup(t, "sin orden propio", allNames(t, svc, everything), mixedNames...)

	// Restaurar una lista o aplicarle un orden de país no descoloca las demás.
	inTDTOrder := []string{
		"1 Bob Esponja", "2 La 1", "3 RTVE La Promesa", "4 La 2", "5 NCIS", "6 24h",
		"7 Real Madrid TV", "8 BOM Cine", "9 El Comisario", "10 Embrujadas", "11 Al salir de clase",
	}
	must(t, svc.ResetLibraryChannelOrder(ctx, "tdtchannels"))
	wantLineup(t, "TDT restaurada", allNames(t, svc, everything), inTDTOrder...)
	must(t, svc.ReplaceAllChannelsOrder(ctx, mixed(t, repos), nil))
	_, err = svc.ApplyChannelOrderPreset(ctx, "tdtchannels", "es")
	must(t, err)
	wantLineup(t, "TDT como en la tele", allNames(t, svc, everything), inTDTOrder...)

	must(t, svc.ResetAllChannelsOrder(ctx))
	wantLineup(t, "todo restaurado", allNames(t, svc, everything)[:3], "1 La 1", "2 La 2", "8 24h")
	if err := svc.ReplaceAllChannelsOrder(ctx, []string{"no-existe"}, nil); err == nil {
		t.Error("aceptó un canal que no existe")
	}
}

// Los canales que llegan después de ordenar todo van al final y no pisan el
// número de otro.
func TestAllLists_CanalesNuevosAlFinal(t *testing.T) {
	ctx := context.Background()
	svc, repos := spanishLineup(t)
	order := mixed(t, repos)
	must(t, svc.ReplaceAllChannelsOrder(ctx, order[:9], nil)) // como si Embrujadas y Al salir de clase fueran nuevos
	must(t, svc.ReplaceChannelOrder(ctx, "u", order[:9], nil))
	wantLineup(t, "nuevos de Pluto", allNames(t, svc, everything)[8:], "9 El Comisario", "1012 Embrujadas", "1149 Al salir de clase")

	must(t, svc.ReplaceAllChannelsOrder(ctx, append(append([]string{}, order[:3]...), order[4:]...), nil))
	must(t, svc.ResetChannelOrder(ctx, "u"))
	wantLineup(t, "24h trae el 8, que ya tiene otro", allNames(t, svc, everything)[9:], "10 Al salir de clase", "11 24h")
}

func TestAllLists_EnAntena(t *testing.T) {
	svc, repos := spanishLineup(t)
	ctx, now := context.Background(), time.Now()
	onAir := ids(t, repos, [2]string{"tdtchannels", "La 1"}, [2]string{"tdtchannels", "24h"}, [2]string{"plutotv", "NCIS"},
		// Repetido: en la lista del usuario ya está el de TDT.
		[2]string{"samsungtvplus", "Real Madrid TV"})
	for _, id := range onAir {
		must(t, repos.EPGPrograms.ReplaceForChannel(ctx, id, []*iptvmodel.EPGProgram{
			{ID: id, ChannelID: id, Title: "x", StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)},
		}))
	}
	must(t, svc.SetChannelVisibility(ctx, "u", onAir[1], true))

	got, err := svc.ChannelsOnAir(ctx, "u", everything)
	must(t, err)
	wantLineup(t, "en antena", numbered(got), "1 La 1", "1011 NCIS")
	got, err = svc.ChannelsOnAir(ctx, "u", func(id string) bool { return id == "plutotv" })
	must(t, err)
	wantLineup(t, "solo Pluto", numbered(got), "1011 NCIS")
}
