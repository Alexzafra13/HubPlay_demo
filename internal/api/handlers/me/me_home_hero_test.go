package me

import (
	"slices"
	"strconv"
	"testing"

	librarymodel "hubplay/internal/library/model"
)

func heroItems(prefix string, n int) []librarymodel.HomeRecommendation {
	out := []librarymodel.HomeRecommendation{}
	for i := range n {
		out = append(out, librarymodel.HomeRecommendation{ID: prefix + strconv.Itoa(i)})
	}
	return out
}

func reasons(picks []heroPick) []heroReason {
	out := []heroReason{}
	for _, p := range picks {
		out = append(out, p.reason)
	}
	return out
}

func ids(picks []heroPick) []string {
	out := []string{}
	for _, p := range picks {
		out = append(out, p.ID)
	}
	return out
}

func TestPickHero(t *testing.T) {
	all := func(string) bool { return true }
	pools := map[heroReason][]librarymodel.HomeRecommendation{
		heroNew: heroItems("n", 8), heroPopular: heroItems("p", 3),
		heroRecommended: heroItems("r", 20), heroTopRated: heroItems("t", 20),
	}

	got := pickHero(pools, "ana2026-12-24", all)
	if !slices.Equal(reasons(got), heroMix) {
		t.Errorf("reparto = %v, quiero %v: los estrenos no pueden llenarla", reasons(got), heroMix)
	}
	if got[2].ID != "p0" {
		t.Errorf("popular = %s, quiero lo que ve más gente", got[2].ID)
	}
	if again := pickHero(pools, "ana2026-12-24", all); !slices.Equal(ids(got), ids(again)) {
		t.Error("el mismo día cambia al recargar")
	}
	if slices.Equal(ids(got), ids(pickHero(pools, "ana2026-12-25", all))) {
		t.Error("al día siguiente sale lo mismo")
	}
	if slices.Equal(ids(got), ids(pickHero(pools, "luis2026-12-24", all))) {
		t.Error("dos personas ven lo mismo")
	}

	// Recién llegado y sin añadidos: lo mejor valorado, y solo con imágenes.
	got = pickHero(map[heroReason][]librarymodel.HomeRecommendation{heroTopRated: heroItems("t", 4)}, "x",
		func(id string) bool { return id != "t0" })
	if len(got) != 3 || slices.Contains(ids(got), "t0") {
		t.Errorf("sin historial = %v, quiero t1, t2 y t3", ids(got))
	}

	// Lo mismo en varios grupos sale una vez.
	same := heroItems("x", 2)
	got = pickHero(map[heroReason][]librarymodel.HomeRecommendation{
		heroNew: same, heroRecommended: same, heroTopRated: same, heroPopular: same}, "x", all)
	if len(got) != 2 || got[0].ID == got[1].ID {
		t.Errorf("repetidos = %v", ids(got))
	}
}
