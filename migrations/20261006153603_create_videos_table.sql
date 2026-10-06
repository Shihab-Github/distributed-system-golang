-- +goose Up
CREATE TABLE videos (id SERIAL PRIMARY KEY, title TEXT NOT NULL, genre TEXT NOT NULL, duration_minutes INTEGER NOT NULL); INSERT INTO videos (title, genre, duration_minutes) VALUES ('Inception', 'Sci-Fi', 148);

-- +goose Down
DROP TABLE videos;
