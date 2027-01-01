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
	ticker := time.NewTicker(time.Millisecond * 33)

	decayTicker := time.NewTicker(time.Second)

	roundTicker := time.NewTicker(roundDuration)

	roundEndsAt := time.Now().Add(roundDuration)

	updateChansMap := make(map[int64]chan ClientUpdate)

	// Subsequent pellet IDs should start after last value from the initial group
	nextPelletId := pelletCount

	playerMap := make(map[int64]player)

	for {
		select {
		case msg := <-inputChan:
			handleClientMsg(msg, playerMap, updateChansMap)
		case <-ticker.C:
			// Only players have update channels
			syncBots(playerMap, len(updateChansMap))
			steerBots(playerMap)

			pelletsEaten := 0

			for playerId, thisPlayer := range playerMap {
				if thisPlayer.isDead {
					continue
				}

				for i, thisPiece := range thisPlayer.pieces {
					thisPlayer.pieces[i].position = moveBlob(thisPiece, thisPlayer.cursorTarget)
					launchPiece(&thisPlayer.pieces[i])
				}
				// Runs 3 times because pushing one pair of pieces can push into a third piece
				for range pushPasses {
					pushApart(&thisPlayer)
				}
				mergePieces(&thisPlayer)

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
// A join msg adds the player at a random position, a leave msg removes the player and closes their update channel.
// Otherwise it updates the player's cursor target, and updates the player's pieces during a split.
// Player score is saved if leaving.
func handleClientMsg(msg ClientMsg, playerMap map[int64]player, updateChansMap map[int64]chan ClientUpdate) {
	if msg.isJoining {
		updateChansMap[msg.id] = msg.updateChan
		initialPos := randomSpawn()
		playerMap[msg.id] = player{
			name:         msg.name,
			googleID:     msg.googleID,
			color:        msg.color,
			cursorTarget: initialPos,
			pieces:       []piece{newPiece(initialPos, initialPlayerMass)},
		}
		log.Println("Ticker Loop chans map has ", len(updateChansMap), " players remaining")
	} else if msg.isLeaving {
		finishLife(playerMap[msg.id])
		close(updateChansMap[msg.id])
		delete(updateChansMap, msg.id)
		delete(playerMap, msg.id)
		log.Println("Player ID ", msg.id, " left, ", len(playerMap), " players remaining")
	} else {
		thisPlayer := playerMap[msg.id]
		thisPlayer.cursorTarget = msg.cursorPos
		if msg.isSplitting && !thisPlayer.isDead {
			splitPieces(&thisPlayer)
		}
		playerMap[msg.id] = thisPlayer
	}
}

// buildBlobsMap builds and returns the map of every living player's blobUpdate for client updates.
// There is one blobUpdate per player piece, each keyed by its ID.
func buildBlobsMap(playerMap map[int64]player) map[int64]blobUpdate {
	AllBlobs := make(map[int64]blobUpdate)
	for _, player := range playerMap {

		// Dead players aren't drawn for anyone so they're omitted from AllBlobs in the clients' updates
		if player.isDead {
			continue
		}

		for _, thisPiece := range player.pieces {
			AllBlobs[thisPiece.id] = blobUpdate{
				thisPiece.position.X,
				thisPiece.position.Y,
				thisPiece.position.R,
				player.name,
				player.color,
			}
		}
	}

	return AllBlobs
}

// randomSpawn returns a posUpdate with random X/Y positions and an r of initialPlayerRadius for a new or restarting player.
func randomSpawn() posUpdate {
	return posUpdate{
		initialPlayerRadius/2 + rand.Intn(worldSize-initialPlayerRadius),
		initialPlayerRadius/2 + rand.Intn(worldSize-initialPlayerRadius),
		initialPlayerRadius,
	}
}

// resetRound clears and respawns every pellet in pelletMap and respawns every living player at a random position with the same radius (initialPlayerRadius).
func resetRound(playerMap map[int64]player) {
	clear(pelletMap)
	initializePelletMap()

	for playerId, player := range playerMap {
		if !player.isDead {
			finishLife(player)
			newPosUpdate := randomSpawn()
			player.pieces = []piece{newPiece(newPosUpdate, initialPlayerMass)}
			player.cursorTarget = newPosUpdate
			player.score = 0
			playerMap[playerId] = player
		}
	}
}
