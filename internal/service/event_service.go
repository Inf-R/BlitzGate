package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/google/uuid"
)

type EventService struct {
	events domain.EventRepository
	cache  domain.EventCache
	logger *slog.Logger
}

func NewEventService(events domain.EventRepository, cache domain.EventCache, logger *slog.Logger) *EventService {
	return &EventService{
		events: events,
		cache:  cache,
		logger: logger,
	}
}

func (s *EventService) CreateEvent(ctx context.Context, adminID string, input domain.CreateEventInput) (*domain.Event, error) {
	if !input.SaleEndsAt.After(input.SaleStartsAt) {
		return nil, fmt.Errorf("%w: sale_ends_at must be after sale_starts_at", domain.ErrInvalidInput)
	}

	event := &domain.Event{
		Title:        strings.TrimSpace(input.Title),
		Description:  strings.TrimSpace(input.Description),
		SaleStartsAt: input.SaleStartsAt.UTC(),
		SaleEndsAt:   input.SaleEndsAt.UTC(),
		Status:       domain.EventStatusPublished,
		CreatedBy:    adminID,
	}

	tiers := make([]domain.TicketTier, 0, len(input.Tiers))
	for _, t := range input.Tiers {
		tiers = append(tiers, domain.TicketTier{
			Name:       strings.TrimSpace(t.Name),
			PriceIDR:   t.PriceIDR,
			TotalStock: t.TotalStock,
		})
	}

	created, err := s.events.CreateWithTiers(ctx, event, tiers)
	if err != nil {
		return nil, err
	}

	if s.cache != nil {
		if cacheErr := s.cache.InvalidateAllLists(ctx); cacheErr != nil && s.logger != nil {
			s.logger.Warn("failed to invalidate event list cache", slog.Any("error", cacheErr))
		}
	}

	return created, nil
}

func (s *EventService) ListEvents(ctx context.Context, limit, offset int) ([]domain.Event, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	if s.cache != nil {
		cached, hit, err := s.cache.GetEventList(ctx, limit, offset)
		if err != nil && s.logger != nil {
			s.logger.Warn("event list cache read failed", slog.Any("error", err))
		} else if hit {
			return cached, nil
		}
	}

	events, err := s.events.ListPublished(ctx, limit, offset)
	if err != nil {
		return nil, err
	}

	if s.cache != nil {
		if err := s.cache.SetEventList(ctx, limit, offset, events); err != nil && s.logger != nil {
			s.logger.Warn("event list cache write failed", slog.Any("error", err))
		}
	}

	return events, nil
}

func (s *EventService) GetEvent(ctx context.Context, id string) (*domain.Event, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("%w: invalid event id", domain.ErrInvalidInput)
	}

	if s.cache != nil {
		cached, hit, err := s.cache.GetEvent(ctx, id)
		if err != nil && s.logger != nil {
			s.logger.Warn("event cache read failed", slog.String("event_id", id), slog.Any("error", err))
		} else if hit {
			return cached, nil
		}
	}

	event, err := s.events.FindByIDWithTiers(ctx, id)
	if err != nil {
		return nil, err
	}

	if s.cache != nil {
		if err := s.cache.SetEvent(ctx, event); err != nil && s.logger != nil {
			s.logger.Warn("event cache write failed", slog.String("event_id", id), slog.Any("error", err))
		}
	}

	return event, nil
}
