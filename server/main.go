package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

var worldSize = worldSizeFromEnv()

const areaPerPellet = 80000                             // Based on the original ratio of map size to pellet count: (2000 * 2000) / 50 = 80000 area per pellet
var pelletCount = worldSize * worldSize / areaPerPellet // Pellet count scales with map size. Total pellets = total map area / areaPerPellet

const initialPlayerRadius = 50
const decayPercent = 0.002                                                // Percent of blob mass that is lost per second after exceeding decayStartMass
const initialPlayerMass = initialPlayerRadius * initialPlayerRadius / 100 // Starting mass, worked out from radiusFor() -> radius = 10 * sqrt(mass) -> mass = radius^2 / 100
const decayStartMass = 100                                                // Threshold where mass decay starts (radiusFor(100) gives an R of 100)
const maxPlayerMass = 900                                                 // Maximum mass a blob can reach (radiusFor(900) gives an R of 300)
const roundDuration = 15 * time.Minute                                    // Each round is 15 mins
const minBlobs = 25                                                       // The minimum number of blobs on the map, bots + humans
const fleeRadius = 400                                                    // Bot only runs from larger blobs that are within this many pixels
var botsDisabled = os.Getenv("NO_BOTS") == "1"                            // Env var for toggling bots, disabled during tests
const leaderBoardSize = 5                                                 // How many players with the highest masses are shown on the leaderboard
const viewDistance = 2000                                                 // Distance that players can view around their blob's center
const maxNameLength = 18                                                  // Max char count for a custom name
const maxPelletMass = 3                                                   // Each pellet's mass is random between [1, maxPelletMass]

// Initial threshold for snapping to cursor. Also used to scale down the new step sizes as blobs grow.
const stepSize = 12.5

// Client ID generator
var counter atomic.Int64

// Used by handlers to send client conn updates to ticker loop
var tickerInputChan = make(chan ClientMsg)

func main() {
	initializePelletMap()

	fileServer := http.FileServer(http.Dir("./static"))
	http.Handle("/", fileServer)
	http.HandleFunc("/auth/google/login", loginHandler)

	// Open up conn to scores DB
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "agoio.db"
	}
	db := openDB(dbPath)
	http.HandleFunc("/ws", wsHandler(db))
	http.HandleFunc("/top-scores", topScoresHandler(db))
	http.HandleFunc("/auth/google/callback", callbackHandler(db))
	http.HandleFunc("/auth/logout", logoutHandler(db))
	http.HandleFunc("/me", meHandler(db))
	go saveScores(db)

	go GameTickerLoop(tickerInputChan)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8090"
	}
	err := http.ListenAndServe(":"+port, nil)
	if err != nil {
		log.Fatalf("Server error: %s", err)
	}
}

// worldSizeFromEnv pulls the WORLD_SIZE env var to determine the size of the map length and width, else it defaults to 14000.
func worldSizeFromEnv() int {
	w := os.Getenv("WORLD_SIZE")

	if w == "" {
		return 14000
	}

	wSize, err := strconv.Atoi(w)
	if err != nil {
		log.Fatalf("Bad value for env var WORLD_SIZE: %s", w)
	}

	return wSize
}
