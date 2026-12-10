package main

import (
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

const worldSize = 2000
const pelletCount = 50
const initialPlayerRadius = 50
const decayPercent = 0.01                                                 // Percent of blob mass that is lost per second after exceeding decayStartMass
const initialPlayerMass = initialPlayerRadius * initialPlayerRadius / 100 // Starting mass of a new blob, (radiusFor(50 * 50 / 100 = 25) currently gives an R of 50)
const decayStartMass = 100                                                // Threshold where mass decay starts (radiusFor(100) gives an R of 100)
const maxPlayerMass = 900                                                 // Maximum mass a blob can reach (radiusFor(900) gives an R of 300)
const roundDuration = 15 * time.Minute                                    // Each round is 15 mins
const botCount = 3                                                        // Bots when the bot condition is triggered
const minHumans = 2                                                       // Minimum number of human players for the bots to be removed
const fleeRadius = 400                                                    // Bot only runs from larger blobs that are within this many pixels
var botsDisabled = os.Getenv("NO_BOTS") == "1"                            // Env var for toggling bots, disabled during tests
const leaderBoardSize = 5                                                 // How many players with the highest masses are shown on the leaderboard

// Initial threshold for snapping to cursor. Also used to scale down the new step sizes as blobs grow.
const stepSize = 5.0

// Client ID generator
var counter atomic.Int64

// Used by handlers to send client conn updates to ticker loop
var tickerInputChan = make(chan ClientMsg)

func main() {
	initializePelletMap()

	fileServer := http.FileServer(http.Dir("./static"))
	http.Handle("/", fileServer)
	http.HandleFunc("/ws", wsHandler)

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
