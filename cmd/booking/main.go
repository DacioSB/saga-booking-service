// cmd/booking/main.go
package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	_ "github.com/mattn/go-sqlite3"

	"github.com/yourusername/booking-service/internal/booking"
	"github.com/yourusername/booking-service/internal/http"
	"github.com/yourusername/booking-service/internal/messaging"
	outboxPublisher "github.com/yourusername/booking-service/internal/outbox"
	outboxRepo "github.com/yourusername/booking-service/internal/outbox"
	sqliteRepo "github.com/yourusername/booking-service/internal/repository/sqlite"
)

func main() {
	// 1. Initialize Database
	db, err := sql.Open("sqlite3", "./booking.db")
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	// Create tables
	if err := initDB(db); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// 2. Initialize Repositories
	sqlBookingRepo := sqliteRepo.NewBookingRepository(db)
	sqlOutboxRepo := sqliteRepo.NewOutboxRepository(db)

	// We create an adapter so our sqlite repo satisfies the domain interface
	bookingAdapter := &bookingRepoAdapter{repo: sqlBookingRepo}
	outboxAdapter := &outboxRepoAdapter{repo: sqlOutboxRepo}

	// 3. Initialize Messaging
	rabbitURL := "amqp://guest:guest@localhost:5672/"
	rabbitPublisher, err := messaging.NewRabbitMQPublisher(rabbitURL)
	if err != nil {
		log.Fatalf("Failed to connect to RabbitMQ: %v", err)
	}
	defer rabbitPublisher.Close()

	// 4. Initialize Service
	bookingService := booking.NewService(db, bookingAdapter, outboxAdapter)

	// 5. Initialize Outbox Publisher
	outboxPub := outboxPublisher.NewPublisher(outboxAdapter, rabbitPublisher)

	// 6. Start Outbox Publisher in background
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go outboxPub.Start(ctx)

	// 7. Initialize HTTP Server
	handler := http.NewHandler(bookingService)
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Post("/book", handler.CreateBooking)

	srv := &http.Server{
		Addr:    ":8080",
		Handler: r,
	}

	// Graceful shutdown setup
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()
	log.Println("Booking Service listening on :8080")

	<-done
	log.Println("Shutting down server...")
	cancel() // Stop outbox publisher
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	srv.Shutdown(shutdownCtx)
	log.Println("Server stopped.")
}

// Helper to init tables
func initDB(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS bookings (id TEXT PRIMARY KEY, room_id TEXT, user_id TEXT, status TEXT);
		CREATE TABLE IF NOT EXISTS outbox (id TEXT PRIMARY KEY, payload BLOB, status TEXT);
	`)
	return err
}

// Adapter types to bridge concrete sqlite repos to domain interfaces
type bookingRepoAdapter struct {
	repo *sqliteRepo.BookingRepository
}
func (a *bookingRepoAdapter) Save(ctx context.Context, tx booking.Tx, b *booking.Booking) error {
	// We assert that our domain Tx is actually a sql.Tx adapter
	sqlTx := tx.(*sqlTxAdapter).Tx
	return a.repo.Save(ctx, sqlTx, b)
}

type outboxRepoAdapter struct {
	repo *sqliteRepo.OutboxRepository
}
func (a *outboxRepoAdapter) Save(ctx context.Context, tx booking.Tx, e *outboxRepo.Event) error {
	sqlTx := tx.(*sqlTxAdapter).Tx
	return a.repo.Save(ctx, sqlTx, e)
}
func (a *outboxRepoAdapter) FetchPending(ctx context.Context) ([]outboxRepo.Event, error) {
	return a.repo.FetchPending(ctx)
}
func (a *outboxRepoAdapter) MarkProcessed(ctx context.Context, eventID string) error {
	return a.repo.MarkProcessed(ctx, eventID)
}