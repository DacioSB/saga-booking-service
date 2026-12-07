package outbox

import (
	"context"
	"log"
	"time"
)

type Publisher struct {
	repo Repository
	messaging MessagingPublisher
	ticker *time.Ticker
}

type MessagingPublisher interface {
	Publish(queue string, payload []byte) error
}

func NewPublisher(repository Repository, messaging MessagingPublisher) *Publisher  {
	return &Publisher{
		repo: repository,
		messaging: messaging,
		ticker: time.NewTicker(1 * time.Second),
	}
}

func (p *Publisher) Start(ctx context.Context) {
	log.Println("Starting Outbox Publisher...")
	for  {
		select {
		case <- p.ticker.C:
			events, err := p.repo.FetchPending(ctx)
			if err != nil {
				log.Printf("Error fetching pending events: %v\n", err)
				continue
			}
			for _, e := range events {
				err := p.messaging.Publish("booking_events", e.Payload)
				if err != nil {
					log.Printf("Failed to publish event %s: %v\n", e.ID, err)
					continue
				}
				err = p.repo.MarkProcessed(ctx, e.ID)
				if err != nil {
					log.Printf("Failed to mark event %s as processed: %v\n", e.ID, err)
				}
			}
		case <- ctx.Done():
			log.Println("Stopping Outbox Publisher")
			p.ticker.Stop()
			return
		}
	}
}