package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
)

const encodeQueue = "video_encoding"

type Video struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Genre    string `json:"genre"`
	Duration int    `json:"duration_minutes"`
	Status   string `json:"status"`
}

type CreateVideoRequest struct {
	Title    string `json:"title"`
	Genre    string `json:"genre"`
	Duration int    `json:"duration_minutes"`
}

type EncodeJob struct {
	VideoId int    `json:"video_id"`
	Title   string `json:"title"`
}

var port string

var rdb = redis.NewClient(&redis.Options{
	Addr: "localhost:6379",
})

var ctx = context.Background()
var dbPool *pgxpool.Pool
var rabbitConn *amqp.Connection

func fetchCatalogFromDB() ([]Video, error) {
	rows, err := dbPool.Query(ctx, "SELECT * FROM videos WHERE status = 'ready'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var videos []Video

	for rows.Next() {
		var v Video
		err := rows.Scan(&v.ID, &v.Title, &v.Genre, &v.Duration, &v.Status)
		if err != nil {
			return nil, err
		}
		videos = append(videos, v)
	}

	return videos, nil
}

func catalogHandler(w http.ResponseWriter, r *http.Request) {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("Handling request from %s", port)
	w.Header().Set("Content-Type", "application/json")

	cached, err := rdb.Get(ctx, "catalog").Result()
	if err == nil {
		log.Printf("Retrieving data from cache")
		w.Write([]byte(cached))
		return
	}

	data, err := fetchCatalogFromDB()
	if err != nil {
		http.Error(w, "Failed to fetch catalog", http.StatusInternalServerError)
		log.Printf("DB error: %v", err)
		return
	}
	jsonData, _ := json.Marshal(data)

	rdb.Set(ctx, "catalog", jsonData, 10*time.Second)

	w.Write(jsonData)
}

func setupRabbitMQ() error {
	var err error
	rabbitConn, err = amqp.Dial("amqp://guest:guest@localhost:5672/")
	if err != nil {
		return err
	}

	ch, err := rabbitConn.Channel()
	if err != nil {
		return err
	}

	defer ch.Close()

	_, err = ch.QueueDeclare(encodeQueue, true, false, false, false, nil)
	return err
}

func publishEncodeJob(v Video) error {
	ch, err := rabbitConn.Channel()
	if err != nil {
		return err
	}

	defer ch.Close()

	body, err := json.Marshal(EncodeJob{VideoId: v.ID, Title: v.Title})
	if err != nil {
		return err
	}

	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	return ch.PublishWithContext(pubCtx, "", encodeQueue, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Body:         body,
	})
}

func createVideoHandler(w http.ResponseWriter, r *http.Request) {
	var req CreateVideoRequest

	decoder := json.NewDecoder(r.Body)
	decodeErr := decoder.Decode(&req)
	if decodeErr != nil {
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}

	titleMissing := req.Title == ""
	genreMissing := req.Genre == ""
	durationInvalid := req.Duration <= 0

	if titleMissing || genreMissing || durationInvalid {
		http.Error(w, "title, genre and a positive duration_minutes are required", http.StatusBadRequest)
		return
	}

	var v Video

	insertSQL := `INSERT INTO videos (title, genre, duration_minutes, status)
				  VALUES($1, $2, $3, 'pending')
				  RETURNING id, title, genre, duration_minutes, status`

	row := dbPool.QueryRow(ctx, insertSQL, req.Title, req.Genre, req.Duration)
	insertErr := row.Scan(&v.ID, &v.Title, &v.Genre, &v.Duration, &v.Status)
	if insertErr != nil {
		log.Printf("DB insert error: %v", insertErr)
		http.Error(w, "Failed to save video", http.StatusInternalServerError)
		return
	}

	publishErr := publishEncodeJob(v)
	if publishErr != nil {
		log.Printf("publish error for video %d: %v", v.ID, publishErr)
		http.Error(w, "Video saved but failed to queue encoding", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)

	encoder := json.NewEncoder(w)
	encoder.Encode(v)

}

func main() {

	// ----- Connect to postgres ------
	var dbErr error
	dbPool, dbErr = pgxpool.New(ctx, "postgres://streamhub:streamhub@localhost:5432/streamhub")

	if dbErr != nil {
		log.Fatalf("Unable to connect to postgres: %v", dbErr)
	}

	defer dbPool.Close()

	// ----- Connect to RabbitMQ and declare the queue -----
	rabbitErr := setupRabbitMQ()
	if rabbitErr != nil {
		log.Fatalf("Unable to connect to RabbitMQ: %v", rabbitErr)
	}

	defer rabbitConn.Close()

	// ----- Register the API routes -----
	http.HandleFunc("/catalog", catalogHandler)
	http.HandleFunc("POST /videos", createVideoHandler)

	// ------ Decide which port to listen on -----
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// ------ Start the server -----
	log.Printf("Streamhub server is starting on %s", port)
	serverErr := http.ListenAndServe(":"+port, nil)
	log.Fatal(serverErr)
}
