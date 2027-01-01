package main

import (
	"math"
	"math/rand"
	"time"
)

// syncBots clears bots if there are no players or bots are disabled. Else it adds/removes bots until there are minBlobs blobs in total (humans + bots).
func syncBots(playerMap map[int64]player, humans int) {
	if humans == 0 || botsDisabled {
		for playerId, player := range playerMap {
			if player.isBot {
				delete(playerMap, playerId)
			}
		}
	} else {
		botsNeeded := minBlobs - humans
		currentBotsCount := 0
		for playerId, thisPlayer := range playerMap {
			if thisPlayer.isBot {
				currentBotsCount += 1

				// Eaten bots respawn immediately
				if thisPlayer.isDead {
					botPos := randomSpawn()
					playerMap[playerId] = player{
						name:         thisPlayer.name,
						cursorTarget: botPos,
						pieces:       []piece{newPiece(botPos, initialPlayerMass)},
						isBot:        true,
						color:        thisPlayer.color,
					}
				}
			}
		}

		for playerId, thisPlayer := range playerMap {
			if thisPlayer.isBot && currentBotsCount > botsNeeded {
				delete(playerMap, playerId)
				currentBotsCount -= 1
			}
		}

		for range botsNeeded - currentBotsCount {
			botId := counter.Add(1)
			botPos := randomSpawn()

			newBot := player{
				name:         randomName(),
				cursorTarget: botPos,
				pieces:       []piece{newPiece(botPos, initialPlayerMass)},
				isDead:       false,
				isBot:        true,
				color:        rand.Intn(blobColorCount),
			}
			playerMap[botId] = newBot
		}
	}
}

// steerBots updates the cursorTarget of every living bot player.
// In order of priority, steerBots either 1: Steers away from the nearest larger piece within fleeRadius, 2: Steers towards the nearest living smaller piece or 3: Moves the bots in a random direction for a random amount of time between 1 and 5 seconds.
func steerBots(playerMap map[int64]player) {
	now := time.Now()

	for playerId, thisPlayer := range playerMap {
		if !thisPlayer.isBot || thisPlayer.isDead {
			continue
		}

		nearestLarger, found := nearestLargerBlob(playerMap, playerId)
		if found {
			dx := thisPlayer.pieces[0].position.X - nearestLarger.X
			dy := thisPlayer.pieces[0].position.Y - nearestLarger.Y
			dist := math.Hypot(float64(dx), float64(dy))

			if dist > 0 {
				thisPlayer.cursorTarget.X = thisPlayer.pieces[0].position.X + int(float64(dx)/dist*1000)
				thisPlayer.cursorTarget.Y = thisPlayer.pieces[0].position.Y + int(float64(dy)/dist*1000)
				playerMap[playerId] = thisPlayer
				continue
			}
		}

		nearestSmaller, found := nearestSmallerBlob(playerMap, playerId)
		if found {
			thisPlayer.cursorTarget.X = nearestSmaller.X
			thisPlayer.cursorTarget.Y = nearestSmaller.Y
			playerMap[playerId] = thisPlayer
			continue
		}

		if now.After(thisPlayer.wanderUntil) {
			angle := rand.Float64() * 2 * math.Pi

			thisPlayer.cursorTarget.X = thisPlayer.pieces[0].position.X + int(math.Cos(angle)*2500)
			thisPlayer.cursorTarget.Y = thisPlayer.pieces[0].position.Y + int(math.Sin(angle)*2500)

			thisPlayer.wanderUntil = now.Add(time.Duration(1000+rand.Intn(4001)) * time.Millisecond)

			playerMap[playerId] = thisPlayer
		}
	}
}

// nearestSmallerBlob returns the position of the nearest living player's piece that is smaller than the given bot's blob, and it returns a bool representing whether a smaller piece was actually found.
func nearestSmallerBlob(playerMap map[int64]player, botId int64) (posUpdate, bool) {
	botPos := playerMap[botId].pieces[0].position
	var selectedPosition posUpdate
	found := false
	dist := math.Inf(1)

	for thisPlayerId, thisPlayer := range playerMap {
		if thisPlayerId == botId || thisPlayer.isDead {
			continue
		}

		for _, thisPiece := range thisPlayer.pieces {
			distToPiece := distance(thisPiece.position.X, thisPiece.position.Y, botPos.X, botPos.Y)
			if thisPiece.position.R < botPos.R && distToPiece < dist {
				dist = distToPiece
				selectedPosition = thisPiece.position
				found = true
			}
		}
	}

	return selectedPosition, found
}

// nearestLargerBlob returns the position of the nearest living player piece that is larger than the given bot's blob and whose edge is within fleeRadius of the bot. It also returns a bool representing whether a larger piece was actually found.
func nearestLargerBlob(playerMap map[int64]player, botId int64) (posUpdate, bool) {
	botPos := playerMap[botId].pieces[0].position
	var selectedPosition posUpdate
	found := false
	dist := math.Inf(1)

	for thisPlayerId, thisPlayer := range playerMap {
		if thisPlayerId == botId || thisPlayer.isDead {
			continue
		}

		for _, thisPiece := range thisPlayer.pieces {
			distToEdge := distance(thisPiece.position.X, thisPiece.position.Y, botPos.X, botPos.Y) - float64(thisPiece.position.R)
			if thisPiece.position.R > botPos.R && distToEdge < dist && distToEdge < fleeRadius {
				dist = distToEdge
				selectedPosition = thisPiece.position
				found = true
			}
		}
	}

	return selectedPosition, found
}
