package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"

	// _ loads driver without using it by name
	_ "modernc.org/sqlite"
)

type scoreEntry struct {
	Name     string
	Score    int
	googleID string // lowercase so it's left out of /top-scores JSON
}

var finishedLives = make(chan scoreEntry, 100)

func openDB(path string) *sql.DB {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		log.Fatalf("Error opening database: %s", err)
	}
	// SQLite only allows one writer at a time
	db.SetMaxOpenConns(1)

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS scores (
			id INTEGER PRIMARY KEY,
			google_id TEXT,
			name TEXT NOT NULL,
			score INTEGER NOT NULL
	)`)
	if err != nil {
		log.Fatalf("Error creating scores table: %s", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
			google_id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatalf("Error creating users table: %s", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sessions (
			token TEXT PRIMARY KEY,
			google_id TEXT NOT NULL
	)`)
	if err != nil {
		log.Fatalf("Error creating sessions table: %s", err)
	}

	return db
}

func saveScores(db *sql.DB) {
	for life := range finishedLives {
		_, err := db.Exec("INSERT INTO scores (google_id, name, score) VALUES (NULLIF(?, ''), ?, ?)", life.googleID, life.Name, life.Score)
		if err != nil {
			log.Println("Error saving score: ", err)
		}
	}
}

// finishLife queues a player's score to be saved when their life ends.
func finishLife(p player) {
	// Nothing to save for bots, a score of 0, or players who already died (score was already saved)
	if p.isBot || p.isDead || p.score < 1 {
		return
	}

	select {
	case finishedLives <- scoreEntry{p.name, int(p.score), p.googleID}:
	default:
		log.Println("Score queue is full, dropped a score")
	}
}

// topScoresHandler returns a handler that responds with the 5 highest scores of all time as JSON.
func topScoresHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Signed-in players' scores show the account's current name, so renaming updates their old scores too
		// Guests have no account (users.name is NULL from the LEFT JOIN) so they keep the name saved with the score
		// Highest first, and the older score wins a tie
		rows, err := db.Query(`SELECT COALESCE(users.name, scores.name), scores.score
			FROM scores LEFT JOIN users ON users.google_id = scores.google_id
			ORDER BY scores.score DESC, scores.id LIMIT 5`)
		if err != nil {
			log.Println("Error reading top scores: ", err)
			http.Error(w, "Unable to read top scores", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		entries := []scoreEntry{}
		// Next moves to the next row, Scan copies its columns into entry
		for rows.Next() {
			var entry scoreEntry
			if err := rows.Scan(&entry.Name, &entry.Score); err != nil {
				log.Println("Error reading top scores: ", err)
				http.Error(w, "Unable to read top scores", http.StatusInternalServerError)
				return
			}
			entries = append(entries, entry)
		}

		// Next also stops on an error, so check that it actually finished
		if err := rows.Err(); err != nil {
			log.Println("Error reading top scores: ", err)
			http.Error(w, "Unable to read top scores", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(entries)
	}
}
