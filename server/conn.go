package main

import (
	"log"
	"net/http"

	"github.com/gorilla/websocket"
)

var wsUpgrader = websocket.Upgrader{}

// wsHandler upgrades the request to a WebSocket, registers the new player with the ticker loop and writes each ClientUpdate to the conn.
func wsHandler(w http.ResponseWriter, r *http.Request) {
	log.Println("WS path hit")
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

// clientPosReadLoop reads cursor positions from conn (respective client connection) and forwards them to updateChan for processing.
// On a failed read it sends a leave message for the player and exits.
func clientPosReadLoop(conn *websocket.Conn, thisPlayerId int64, updateChan chan<- ClientMsg) {
	for {
		thisPosUpdate := posUpdate{}

		err := conn.ReadJSON(&thisPosUpdate)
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
			id:        thisPlayerId,
			isJoining: false,
			cursorPos: thisPosUpdate,
		}
		updateChan <- cliUpdate
		// log.Print("Client msg received: ", thisPosUpdate)
	}
}

// sendPlayerUpdates sends each player a ClientUpdate on their respective update channel.
// If a player's channel is full, the update is dropped instead of blocking the loop.
func sendPlayerUpdates(playerMap map[int64]player, updateChansMap map[int64]chan ClientUpdate, pelletMapCopy map[int]pellet, allBlobs map[int64]posUpdate, roundSecondsLeft int, leaderboard []LeaderboardEntry) {
	for playerId, player := range playerMap {
		// Bots don't send updates so they don't have a channel
		if player.isBot {
			continue
		}

		thisClientUpdate := ClientUpdate{
			pelletMapCopy,
			player.blobPosition,
			allBlobs,
			player.isDead,
			roundSecondsLeft,
			leaderboard,
		}

		thisPlayerChan := updateChansMap[playerId]
		select {
		case thisPlayerChan <- thisClientUpdate:

		default:
		}
	}
}
