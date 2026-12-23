package db_test

import (
	"context"
	"testing"

	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

func TestHubTVRepository_CanalesYDias(t *testing.T) {
	database := testutil.NewTestDB(t)
	r := db.NewHubTVRepository(testutil.Driver(), database)
	ctx := context.Background()

	ch := db.HubTVChannelRow{ID: "c1", Name: "HubPlay Cine", Number: 1, Template: "cinema", ContentJSON: `{}`, OptionsJSON: `{"on_the_hour":true}`, Enabled: true}
	if err := r.CreateChannel(ctx, ch); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateChannel(ctx, db.HubTVChannelRow{ID: "c0", Name: "HubPlay Series", Number: 0, Template: "series", ContentJSON: `{}`, OptionsJSON: `{}`}); err != nil {
		t.Fatal(err)
	}
	list, err := r.ListChannels(ctx)
	if err != nil || len(list) != 2 || list[0].ID != "c0" || list[1].OptionsJSON != `{"on_the_hour":true}` || !list[1].Enabled {
		t.Fatalf("list: %+v %v", list, err)
	}
	ch.Name = "Cine"
	if ok, err := r.UpdateChannel(ctx, ch); !ok || err != nil {
		t.Fatalf("update: %v %v", ok, err)
	}
	if got, _ := r.GetChannel(ctx, "c1"); got == nil || got.Name != "Cine" {
		t.Errorf("get: %+v", got)
	}
	if got, err := r.GetChannel(ctx, "nope"); got != nil || err != nil {
		t.Errorf("no existe: %+v %v", got, err)
	}

	for _, d := range []string{"2027-03-09", "2027-03-10", "2027-03-11"} {
		if err := r.PutDay(ctx, "c1", db.HubTVDayRow{Day: d, PlanJSON: `{"date":"` + d + `"}`}); err != nil {
			t.Fatal(err)
		}
	}
	// El primero que lo guarda gana.
	if err := r.PutDay(ctx, "c1", db.HubTVDayRow{Day: "2027-03-10", PlanJSON: `otro`}); err != nil {
		t.Fatal(err)
	}
	days, err := r.Days(ctx, "c1", "2027-03-10", "2027-03-11")
	if err != nil || len(days) != 2 || days[0].PlanJSON != `{"date":"2027-03-10"}` {
		t.Fatalf("days: %+v %v", days, err)
	}
	last, err := r.LastDayBefore(ctx, "c1", "2027-03-11")
	if err != nil || last == nil || last.Day != "2027-03-10" {
		t.Fatalf("last: %+v %v", last, err)
	}
	if err := r.DeleteDaysAfter(ctx, "c1", "2027-03-10"); err != nil {
		t.Fatal(err)
	}
	if err := r.PruneDaysBefore(ctx, "2027-03-10"); err != nil {
		t.Fatal(err)
	}
	if days, _ := r.Days(ctx, "c1", "2000-01-01", "2100-01-01"); len(days) != 1 || days[0].Day != "2027-03-10" {
		t.Errorf("tras borrar: %+v", days)
	}
	// Borrar el canal se lleva su parrilla.
	if ok, err := r.DeleteChannel(ctx, "c1"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if days, _ := r.Days(ctx, "c1", "2000-01-01", "2100-01-01"); len(days) != 0 {
		t.Errorf("parrilla huérfana: %+v", days)
	}
}
