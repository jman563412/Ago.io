package main

import (
	"log"
	"maps"
	"math/rand"
	"time"
)

// GameTickerLoop owns all game state and runs forever. It receives join, leave, and cursor messages from inputChan and applies them accordingly.
// It sends each player state updates (~30/sec) and decays large blobs once per second.
func GameTickerLoop(inputChan <-chan ClientMsg) {
	// ~30 ticks/s
	ticker := time.NewTicker(time.Millisecond * 33)

	decayTicker := time.NewTicker(time.Second)

	roundTicker := time.NewTicker(roundDuration)

	roundEndsAt := time.Now().Add(roundDuration)

	// map of client id -> update chan is for blob location + pellet updates (sending)
	updateChansMap := make(map[int64]chan ClientUpdate)

	// Subsequent pellet IDs should start after last value from the initial group
	nextPelletId := pelletCount

	// Same player ids mapped to cursor + blob positions
	playerMap := make(map[int64]player)

	for {
		select {
		case msg := <-inputChan:
			handleClientMsg(msg, playerMap, updateChansMap)
		case <-ticker.C:
			// Only players have update channels
			syncBots(playerMap, len(updateChansMap))
			// Update cursorTarget of bots
			steerBots(playerMap)

			// Track pellets eaten per tick so we can replace them
			pelletsEaten := 0

			// First step updates every player blob position
			for playerId, thisPlayer := range playerMap {
				// Dead players don't update positions
				if thisPlayer.isDead {
					continue
				}

				thisPlayer.blobPosition = moveBlob(thisPlayer)
				pelletsEaten += eatPellets(&thisPlayer)

				playerMap[playerId] = thisPlayer
			}

			nextPelletId = respawnPellets(pelletsEaten, nextPelletId)

			eatPlayers(playerMap)

			leaderboard := buildLeaderBoard(playerMap)

			// Avoid data race from concurrent pelletmap deletes and writes to clients by just giving clients a copy
			pelletMapCopy := make(map[int]pellet)
			maps.Copy(pelletMapCopy, pelletMap)

			AllBlobs := buildBlobsMap(playerMap)

			roundSecondsLeft := int(time.Until(roundEndsAt).Seconds())

			sendPlayerUpdates(playerMap, updateChansMap, pelletMapCopy, AllBlobs, roundSecondsLeft, leaderboard)
		case <-decayTicker.C:
			decayBlobs(playerMap)
		case <-roundTicker.C:
			resetRound(playerMap)
			roundEndsAt = time.Now().Add(roundDuration)
		}
	}
}

// handleClientMsg applies a ClientMsg to the game state.
// A join msg adds the player at a random position, a leave msg removes the player and closes their update channel. Anything else updates the player's cursor target.
// Player score is saved if leaving.
func handleClientMsg(msg ClientMsg, playerMap map[int64]player, updateChansMap map[int64]chan ClientUpdate) {
	if msg.isJoining {
		updateChansMap[msg.id] = msg.updateChan
		initialPos := randomSpawn()
		playerMap[msg.id] = player{
			name:         msg.name,
			googleID:     msg.googleID,
			cursorTarget: initialPos,
			blobPosition: initialPos,
			mass:         initialPlayerMass,
		}
		log.Println("Ticker Loop chans map has ", len(updateChansMap), " players remaining")
	} else if msg.isLeaving {
		finishLife(playerMap[msg.id])
		close(updateChansMap[msg.id])
		delete(updateChansMap, msg.id)
		delete(playerMap, msg.id)
		log.Println("Player ID ", msg.id, " left, ", len(playerMap), " players remaining")
	} else {
		// Update player's cursor position in map
		thisPlayer := playerMap[msg.id]
		thisPlayer.cursorTarget = msg.cursorPos
		playerMap[msg.id] = thisPlayer
	}
}

// buildBlobsMap builds and returns the map of every living player's blobUpdate for client updates, keyed by player ID.
func buildBlobsMap(playerMap map[int64]player) map[int64]blobUpdate {
	AllBlobs := make(map[int64]blobUpdate)
	for playerId, player := range playerMap {

		// Dead players aren't drawn for anyone so they're omitted from AllBlobs in the clients' updates
		if player.isDead {
			continue
		}

		thisBlobUpdate := blobUpdate{
			player.blobPosition.X,
			player.blobPosition.Y,
			player.blobPosition.R,
			player.name,
		}
		AllBlobs[playerId] = thisBlobUpdate
	}

	return AllBlobs
}

// randomSpawn returns a posUpdate with random X/Y positions and an r of initialPlayerRadius for a new or restarting player.
func randomSpawn() posUpdate {
	return posUpdate{
		rand.Intn(worldSize),
		rand.Intn(worldSize),
		initialPlayerRadius,
	}
}

// resetRound clears and respawns every pellet in pelletMap and respawns every living player at a random position with the same radius (initialPlayerRadius).
func resetRound(playerMap map[int64]player) {
	// clear and respawn the full set of pellets
	clear(pelletMap)
	initializePelletMap()

	// Respawn each player at new X/Y positions with the same radius, skipping dead players.
	// Player scores are saved before resetting.
	for playerId, player := range playerMap {
		if !player.isDead {
			finishLife(player)
			newPosUpdate := randomSpawn()
			player.blobPosition = newPosUpdate
			player.cursorTarget = newPosUpdate
			player.mass = initialPlayerMass
			player.score = 0
			playerMap[playerId] = player
		}
	}
}
