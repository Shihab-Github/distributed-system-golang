package main

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

const encodeQueue = "video_encoding"

type EncodeJob struct {
	VideoId int    `json:"video_id"`
	Title   string `json:"title"`
}

var ctx = context.Background()
var dbPool *pgxpool.Pool

func connectToRabbitMQ() (*amqp.Connection, error) {
	conn, dialErr := amqp.Dial("amqp://guest:guest@localhost:5672/")
	if dialErr != nil {
		return nil, dialErr
	}
	return conn, nil
}

func connectToPostgres() (*pgxpool.Pool, error) {
	pool, newErr := pgxpool.New(ctx, "postgres://streamhub:streamhub@localhost:5432/streamhub")
	if newErr != nil {
		return nil, newErr
	}

	pingErr := pool.Ping(ctx)
	if pingErr != nil {
		return nil, pingErr
	}
	return pool, nil
}

func markVideoReady(videoId int) error {
	updateSQL := `UPDATE videos SET status = 'ready' WHERE id = $1`
	_, execErr := dbPool.Exec(ctx, updateSQL, videoId)
	if execErr != nil {
		return execErr
	}
	return nil
}

func openChannelWithQueue(conn *amqp.Connection) (*amqp.Channel, error) {
	ch, channelErr := conn.Channel()
	if channelErr != nil {
		return nil, channelErr
	}

	_, declareErr := ch.QueueDeclare(encodeQueue, true, false, false, false, nil)
	if declareErr != nil {
		ch.Close()
		return nil, declareErr
	}

	return ch, nil
}

func startConsuming(ch *amqp.Channel) (<-chan amqp.Delivery, error) {
	message, consumeErr := ch.Consume(encodeQueue, "", false, false, false, false, nil)
	if consumeErr != nil {
		return nil, consumeErr
	}

	return message, nil
}

func encodeVideo(job EncodeJob) {
	log.Printf("Started encoding video %d (%s)", job.VideoId, job.Title)
	time.Sleep(10 * time.Second) // Simulate encoding time
	log.Printf("Finished encoding video %d (%s)", job.VideoId, job.Title)
}

func handleMessage(msg amqp.Delivery) {
	var job EncodeJob
	unmarshalErr := json.Unmarshal(msg.Body, &job)
	if unmarshalErr != nil {
		log.Printf("Discarding unreadable message: %v", unmarshalErr)
		msg.Nack(false, false)
		return
	}
	encodeVideo(job)
	markErr := markVideoReady(job.VideoId)
	if markErr != nil {
		log.Printf("Failed to mark video %d as ready in database: %v", job.VideoId, markErr)
		msg.Nack(false, true)
		return
	}
	ackErr := msg.Ack(false)
	if ackErr != nil {
		log.Printf("Failed to acknowledge message: %v", ackErr)
	}
}

func main() {
	conn, connErr := connectToRabbitMQ()
	if connErr != nil {
		log.Fatalf("Unable to connect to RabbitMQ: %v", connErr)
	}

	defer conn.Close()

	ch, channelErr := openChannelWithQueue(conn)

	if channelErr != nil {
		log.Fatalf("Unable to setup channel and queue: %v", channelErr)
	}

	defer ch.Close()

	pool, dbErr := connectToPostgres()
	if dbErr != nil {
		log.Fatalf("Unable to connect to PostgreSQL: %v", dbErr)
	}
	dbPool = pool
	defer dbPool.Close()

	messages, consumeErr := startConsuming(ch)
	if consumeErr != nil {
		log.Fatalf("Unable to start consuming: %v", consumeErr)
	}

	log.Printf("Worker is waiting for encoding jobs...")
	for msg := range messages {
		handleMessage(msg)
	}
}
