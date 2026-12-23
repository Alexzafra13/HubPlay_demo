package iptv

// Todas las listas de TV como si fueran una: lo que enseñan la TV en vivo y
// la app, y lo que se ordena con la opción «Todas las listas».

import (
	"context"
	"fmt"
	"slices"

	"hubplay/internal/domain"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// joinLists une las listas: primero los canales ordenados entre todas y luego
// el resto, cada uno con su lista. Habiendo orden conjunto los números van
// siempre hacia arriba: los canales que han llegado después traen el de su
// lista, que ya puede tener otro.
func joinLists(lists ...[]*iptvmodel.Channel) []*iptvmodel.Channel {
	var joint, rest []*iptvmodel.Channel
	for _, ch := range slices.Concat(lists...) {
		if ch.Joint {
			joint = append(joint, ch)
		} else {
			rest = append(rest, ch)
		}
	}
	if len(joint) == 0 {
		return rest
	}
	slices.SortStableFunc(joint, byPlace)
	all := append(joint, rest...)
	last := 0
	for i, ch := range all {
		cp := *ch
		cp.Number = max(ch.Number, last+1)
		last = cp.Number
		all[i] = &cp
	}
	return all
}

// liveTVLists son las bibliotecas de TV activadas, en su orden.
func (s *Service) liveTVLists(ctx context.Context) ([]*librarymodel.Library, error) {
	libs, err := s.libraries.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	libs = slices.DeleteFunc(libs, func(l *librarymodel.Library) bool { return l.ContentType != "livetv" || l.Disabled })
	SortLiveTVLibraries(libs)
	return libs, nil
}

// GetAllChannelsForUser son los canales de todas las listas que puede ver el
// usuario, sin repetidos y en su orden. Con includeHidden salen también los
// que ha ocultado y los que fallan.
func (s *Service) GetAllChannelsForUser(ctx context.Context, userID string, canSee func(libraryID string) bool, includeHidden bool) ([]*iptvmodel.Channel, error) {
	libs, err := s.liveTVLists(ctx)
	if err != nil {
		return nil, err
	}
	var lists [][]*iptvmodel.Channel
	for _, lib := range libs {
		if !canSee(lib.ID) {
			continue
		}
		var channels []*iptvmodel.Channel
		if includeHidden {
			channels, err = s.GetChannelsForUserPersonalisation(ctx, lib.ID, userID)
		} else {
			channels, err = s.GetChannelsForUser(ctx, lib.ID, userID, true)
		}
		if err != nil {
			return nil, err
		}
		if channels, err = s.WithoutRepeated(ctx, lib.ID, userID, canSee, channels); err != nil {
			return nil, err
		}
		lists = append(lists, channels)
	}
	return joinLists(lists...), nil
}

// ChannelsOnAir son los de GetAllChannelsForUser con programa en antena ahora.
func (s *Service) ChannelsOnAir(ctx context.Context, userID string, canSee func(libraryID string) bool) ([]*iptvmodel.Channel, error) {
	channels, err := s.GetAllChannelsForUser(ctx, userID, canSee, false)
	if err != nil {
		return nil, err
	}
	ids, err := s.epgPrograms.ChannelsOnAir(ctx)
	if err != nil {
		return nil, err
	}
	onAir := make(map[string]bool, len(ids))
	for _, id := range ids {
		onAir[id] = true
	}
	return slices.DeleteFunc(channels, func(ch *iptvmodel.Channel) bool { return !onAir[ch.ID] }), nil
}

// GetAllChannelsForAdmin es lo que ordena el admin con todas las listas a la
// vez, y cuáles tiene ocultos. Los repetidos no salen, salvo los que haya
// ocultado: si no, al guardar dejarían de estarlo.
func (s *Service) GetAllChannelsForAdmin(ctx context.Context) ([]*iptvmodel.Channel, map[string]bool, error) {
	libs, err := s.liveTVLists(ctx)
	if err != nil {
		return nil, nil, err
	}
	hidden := make(map[string]bool)
	var lists [][]*iptvmodel.Channel
	for _, lib := range libs {
		channels, rows, err := s.GetChannelsForLibraryAdmin(ctx, lib.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			if r.Hidden {
				hidden[r.ChannelID] = true
			}
		}
		unique, err := s.WithoutRepeated(ctx, lib.ID, "", func(string) bool { return true }, channels)
		if err != nil {
			return nil, nil, err
		}
		shown := make(map[string]bool, len(unique))
		for _, ch := range unique {
			shown[ch.ID] = true
		}
		lists = append(lists, slices.DeleteFunc(channels, func(ch *iptvmodel.Channel) bool { return !shown[ch.ID] && !hidden[ch.ID] }))
	}
	return joinLists(lists...), hidden, nil
}

// ReplaceAllChannelsOrder guarda para todos un orden conjunto de todas las
// listas.
func (s *Service) ReplaceAllChannelsOrder(ctx context.Context, orderedIDs []string, hiddenIDs map[string]bool) error {
	libs, err := s.liveTVLists(ctx)
	if err != nil {
		return err
	}
	listOf := make(map[string]string)
	byLibrary := make(map[string][]iptvmodel.LibraryChannelOrderEntry, len(libs))
	for _, lib := range libs {
		channels, err := s.channels.ListByLibrary(ctx, lib.ID, false)
		if err != nil {
			return err
		}
		byLibrary[lib.ID] = nil
		for _, ch := range channels {
			listOf[ch.ID] = lib.ID
		}
	}
	for i, id := range orderedIDs {
		libraryID, ok := listOf[id]
		if !ok {
			return domain.NewValidationError(map[string]string{"ordered_channel_ids": "unknown channel " + id})
		}
		byLibrary[libraryID] = append(byLibrary[libraryID], iptvmodel.LibraryChannelOrderEntry{
			ChannelID: id, Position: i + 1, Joint: true, Hidden: hiddenIDs[id],
		})
	}
	return s.libraryChannelOrder.ReplaceAll(ctx, byLibrary)
}

// ResetAllChannelsOrder devuelve cada lista a su orden M3U, una detrás de
// otra y sin nada oculto.
func (s *Service) ResetAllChannelsOrder(ctx context.Context) error {
	libs, err := s.liveTVLists(ctx)
	if err != nil {
		return err
	}
	empty := make(map[string][]iptvmodel.LibraryChannelOrderEntry, len(libs))
	for _, lib := range libs {
		empty[lib.ID] = nil
	}
	return s.libraryChannelOrder.ReplaceAll(ctx, empty)
}
