package scanner

import (
	"cmp"
	"context"
	"slices"
	"strings"

	librarymodel "hubplay/internal/library/model"
)

// mergeRepeatedSeries une las series que una versión anterior partió en una
// por carpeta ("Loki S01", "Loki S02"). Tienen que llamarse igual y ser la
// misma en TMDb: solo con el id se mezclarían dos distintas de las que una
// esté mal identificada. Devuelve si unió alguna.
func (s *Scanner) mergeRepeatedSeries(ctx context.Context, cache *showCache) (merged bool) {
	sameName := make(map[string][]string) // nombre sin año → series
	years := make(map[string][]int)       // serie → años de sus carpetas
	for dir, id := range cache.series {
		r := parseReleaseName(trimSeason(dir))
		name := strings.Join(titleWords(r.Title), " ")
		if !slices.Contains(sameName[name], id) {
			sameName[name] = append(sameName[name], id)
		}
		if r.Year > 0 {
			years[id] = append(years[id], r.Year)
		}
	}
	gone := make(map[string]bool)
	for _, ids := range sameName {
		if len(ids) < 2 {
			continue
		}
		var series []*librarymodel.Item
		for _, id := range ids {
			if item, err := s.items.GetByID(ctx, id); err == nil && !gone[id] {
				series = append(series, item)
			}
		}
		// Se queda la que alguien arregló a mano; si no, la primera.
		slices.SortFunc(series, func(a, b *librarymodel.Item) int {
			if la, lb := s.isLocked(ctx, a.ID), s.isLocked(ctx, b.ID); la != lb {
				if la {
					return -1
				}
				return 1
			}
			return cmp.Or(a.AddedAt.Compare(b.AddedAt), cmp.Compare(a.ID, b.ID))
		})
		for i, keep := range series {
			tmdb := s.tmdbID(ctx, keep.ID)
			if tmdb == "" || gone[keep.ID] {
				continue
			}
			for _, dup := range series[i+1:] {
				if gone[dup.ID] || s.tmdbID(ctx, dup.ID) != tmdb || differentYears(years[keep.ID], years[dup.ID]) {
					continue
				}
				if err := s.mergeSeries(ctx, dup.ID, keep.ID); err != nil {
					s.logger.Warn("merge series failed", "from", dup.ID, "to", keep.ID, "error", err)
					continue
				}
				s.logger.Info("repeated series merged", "from", dup.Title, "to", keep.Title)
				gone[dup.ID], merged = true, true
			}
		}
	}
	return merged
}

func differentYears(a, b []int) bool {
	return len(a) > 0 && len(b) > 0 && !slices.ContainsFunc(a, func(y int) bool { return slices.Contains(b, y) })
}

// mergeSeries: primero las temporadas que están en las dos.
func (s *Scanner) mergeSeries(ctx context.Context, from, to string) error {
	kept := make(map[int]string)
	seasons, err := s.items.ListAll(ctx, librarymodel.ItemFilter{ParentID: to})
	if err != nil {
		return err
	}
	for _, season := range seasons {
		if season.SeasonNumber != nil {
			kept[*season.SeasonNumber] = season.ID
		}
	}
	if seasons, err = s.items.ListAll(ctx, librarymodel.ItemFilter{ParentID: from}); err != nil {
		return err
	}
	for _, season := range seasons {
		if season.SeasonNumber != nil && kept[*season.SeasonNumber] != "" {
			if err := s.mergeItem(ctx, season.ID, kept[*season.SeasonNumber]); err != nil {
				return err
			}
		}
	}
	return s.mergeItem(ctx, from, to)
}

func (s *Scanner) mergeItem(ctx context.Context, from, to string) error {
	images, err := s.images.ListByItem(ctx, from)
	if err != nil {
		return err
	}
	for _, img := range images {
		s.removeImage(ctx, img, "")
	}
	return s.items.Merge(ctx, from, to)
}
