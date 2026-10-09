package main

import (
	"log"

	amqp "github.com/rabbitmq/amqp091-go"
)

const encodeQueue = "video_encoding"

type EncodeJob struct {
	VideoId int    `json:"video_id"`
	Title   string `json:"title"`
}

func connectToRabbitMQ() (*amqp.Connection, error) {
	conn, dialErr := amqp.Dial("amqp://guest:guest@localhost:5672/")
	if dialErr != nil {
		return nil, dialErr
	}
	return conn, nil
}

func openChannelWithQueue(conn *amqp.Connection) (*amqp.Channel, error) {
	ch, channelErr := conn.Channel()
	if channelErr != nil {
		return nil, channelErr
	}

	_, declareErr := ch.QueueDeclare(encodeQueue, true, false, false, false, nil)
	if declareErr != nil {
		return nil, declareErr
	}

	return ch, nil
}

func startConsuming(ch *amqp.Channel)  (-<chan amqp.Delivery, error) {
	message, consumeErr := ch.Consume(encodeQueue, "", false, false, false, false, nil)
	if consumeErr != nil {
		return nil, consumeErr
	}

	return message, nil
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
}
