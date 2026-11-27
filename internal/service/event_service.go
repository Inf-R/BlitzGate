package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/google/uuid"
)

type EventService struct {
	events domain.EventRepository
}

func NewEventService(events domain.EventRepository) *EventService {
	return &EventService{events: events}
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

	return s.events.CreateWithTiers(ctx, event, tiers)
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
	return s.events.ListPublished(ctx, limit, offset)
}

func (s *EventService) GetEvent(ctx context.Context, id string) (*domain.Event, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("%w: invalid event id", domain.ErrInvalidInput)
	}
	return s.events.FindByIDWithTiers(ctx, id)
}
