package main

import (
	"database/sql"
	"log"
	"math"
	"net/http"

	"github.com/gorilla/websocket"
)

var wsUpgrader = websocket.Upgrader{}

// wsHandler upgrades the request to a WebSocket, registers the new player with the ticker loop and writes each ClientUpdate to the conn.
func wsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log.Println("WS path hit")
		name := cleanName(r.URL.Query().Get("name"))
		color := cleanColor(r.URL.Query().Get("color"))
		googleID := googleIDFor(db, r)
		if googleID != "" {
			_, err := db.Exec("UPDATE users SET name = ? WHERE google_id = ?", name, googleID)
			if err != nil {
				log.Println("Error saving name: ", err)
			}
		}

		conn, err := wsUpgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Print("Something wrong with ws connection: ", err)
			return
		}

		thisId := counter.Add(1)
		thisUpdateChan := make(chan ClientUpdate, 5)
		joinMsg := ClientMsg{
			id:         thisId,
			isJoining:  true,
			updateChan: thisUpdateChan,
			name:       name,
			googleID:   googleID,
			color:      color,
		}
		tickerInputChan <- joinMsg

		defer conn.Close()

		go clientPosReadLoop(conn, thisId, tickerInputChan)

		for thisClientUpdate := range thisUpdateChan {
			err := conn.WriteJSON(thisClientUpdate)
			if err != nil {
				log.Println("Error writing ClientUpdate: ", err)
				return
			}
		}
	}
}

// clientPosReadLoop reads cursor positions and split presses from conn (respective client connection) and forwards them to updateChan for processing.
// On a failed read it sends a leave message for the player and exits.
func clientPosReadLoop(conn *websocket.Conn, thisPlayerId int64, updateChan chan<- ClientMsg) {
	for {
		input := clientInput{}

		err := conn.ReadJSON(&input)
		if err != nil {
			log.Print("Error receiving client position: ", err)
			cliLeavingUpdate := ClientMsg{
				id:        thisPlayerId,
				isJoining: false,
				isLeaving: true,
			}
			updateChan <- cliLeavingUpdate
			return
		}

		cliUpdate := ClientMsg{
			id:          thisPlayerId,
			isJoining:   false,
			cursorPos:   posUpdate{X: input.X, Y: input.Y},
			isSplitting: input.Split,
		}
		updateChan <- cliUpdate
	}
}

// sendPlayerUpdates sends each player a ClientUpdate on their respective update channel.
// If a player's channel is full, the update is dropped instead of blocking the loop.
func sendPlayerUpdates(playerMap map[int64]player, updateChansMap map[int64]chan ClientUpdate, pelletMapCopy map[int]pellet, allBlobs map[int64]blobUpdate, roundSecondsLeft int, leaderboard []LeaderboardEntry) {
	for playerId, player := range playerMap {
		// Bots don't send updates so they don't have a channel
		if player.isBot {
			continue
		}

		camera := cameraFor(player)
		view := viewDistanceFor(camera.R)

		nearbyPellets := make(map[int]pellet)
		nearbyBlobs := make(map[int64]blobUpdate)

		for pelletId, thisPellet := range pelletMapCopy {
			if math.Abs(float64(camera.X-thisPellet.X)) <= view &&
				math.Abs(float64(camera.Y-thisPellet.Y)) <= view {
				nearbyPellets[pelletId] = thisPellet
			}
		}

		for blobId, thisBlob := range allBlobs {
			// Add the blob's radius to view so a big blob still shows when only its edge is in range (since coordinates are at the blob's center)
			limit := view + float64(thisBlob.R)

			if math.Abs(float64(camera.X-thisBlob.X)) <= limit &&
				math.Abs(float64(camera.Y-thisBlob.Y)) <= limit {
				nearbyBlobs[blobId] = thisBlob
			}
		}

		thisClientUpdate := ClientUpdate{
			nearbyPellets,
			camera,
			nearbyBlobs,
			player.isDead,
			roundSecondsLeft,
			leaderboard,
			worldSize,
			int(player.score),
		}

		thisPlayerChan := updateChansMap[playerId]
		select {
		case thisPlayerChan <- thisClientUpdate:

		default:
		}
	}
}
