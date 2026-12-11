package main

import (
	"math"
	"math/rand"
	"time"
)

// syncBots clears bots if there are no players or bots are disabled. Else it adds/removes bots until there are minBlobs blobs in total (humans + bots).
func syncBots(playerMap map[int64]player, humans int) {
	// Remove all bots if there are no players or bots are disabled
	if humans == 0 || botsDisabled {
		for playerId, player := range playerMap {
			if player.isBot {
				delete(playerMap, playerId)
			}
		}
	} else {
		botsNeeded := minBlobs - humans
		currentBotsCount := 0
		// Respawns any dead bots already existing in the player map
		for playerId, thisPlayer := range playerMap {
			if thisPlayer.isBot {
				currentBotsCount += 1

				// Eaten bots respawn immediately, no restart button
				if thisPlayer.isDead {
					botPos := randomSpawn()
					playerMap[playerId] = player{
						name:         thisPlayer.name,
						cursorTarget: botPos,
						blobPosition: botPos,
						mass:         initialPlayerMass,
						isBot:        true,
					}
				}
			}
		}

		// If we have too many bots, remove them until there are botsNeeded left.
		for playerId, thisPlayer := range playerMap {
			if thisPlayer.isBot && currentBotsCount > botsNeeded {
				delete(playerMap, playerId)
				currentBotsCount -= 1
			}
		}

		// Spawns any new bots if necessary to match botsNeeded.
		for range botsNeeded - currentBotsCount {
			botId := counter.Add(1)
			botPos := randomSpawn()

			newBot := player{
				name:         randomName(),
				cursorTarget: botPos,
				blobPosition: botPos,
				mass:         initialPlayerMass,
				isDead:       false,
				isBot:        true,
			}
			playerMap[botId] = newBot
		}
	}
}

// steerBots updates the cursorTarget of every living bot player.
// In order of priority, steerBots either 1: Steers towards the nearest living smaller blob 2: Steers away from the nearest larger blob within fleeRadius or 3: Moves the bots in a random direction for a random amount of time between 1 and 5 seconds.
func steerBots(playerMap map[int64]player) {
	now := time.Now()

	for playerId, thisPlayer := range playerMap {
		if !thisPlayer.isBot || thisPlayer.isDead {
			continue
		}

		// Steer bots towards the nearest smaller blob, if there is one.
		nearestSmaller, found := nearestSmallerBlob(playerMap, playerId)
		if found {
			thisPlayer.cursorTarget.X = nearestSmaller.X
			thisPlayer.cursorTarget.Y = nearestSmaller.Y
			playerMap[playerId] = thisPlayer
			// Don't flee or wander around if a smaller blob was found.
			continue
		}

		// Steer bots away from the nearest larger blob if one is within fleeRadius.
		nearestLarger, found := nearestLargerBlob(playerMap, playerId)
		if found {
			dx := thisPlayer.blobPosition.X - nearestLarger.X
			dy := thisPlayer.blobPosition.Y - nearestLarger.Y
			dist := math.Hypot(float64(dx), float64(dy))

			if dist > 0 {
				thisPlayer.cursorTarget.X = thisPlayer.blobPosition.X + int(float64(dx)/dist*1000)
				thisPlayer.cursorTarget.Y = thisPlayer.blobPosition.Y + int(float64(dy)/dist*1000)
				playerMap[playerId] = thisPlayer
				// Don't wander around if a larger blob is within fleeRadius.
				continue
			}
		}

		// Wander around randomly if there are no smaller blobs on the map or larger blobs within fleeRadius.
		if now.After(thisPlayer.wanderUntil) {
			// Pick a random direction from 0-2pi radians
			angle := rand.Float64() * 2 * math.Pi

			// Update cursorTarget to current blob position + 2500 px in the chosen direction
			thisPlayer.cursorTarget.X = thisPlayer.blobPosition.X + int(math.Cos(angle)*2500)
			thisPlayer.cursorTarget.Y = thisPlayer.blobPosition.Y + int(math.Sin(angle)*2500)

			// Update .wanderUntil again to wander some random amount of time between 1-5 seconds
			thisPlayer.wanderUntil = now.Add(time.Duration(1000+rand.Intn(4001)) * time.Millisecond)

			playerMap[playerId] = thisPlayer
		}
	}
}

// nearestSmallerBlob returns the position of the nearest blob that is living and smaller than the given bot's blob, and it returns a bool representing whether a smaller blob was actually found.
func nearestSmallerBlob(playerMap map[int64]player, botId int64) (posUpdate, bool) {
	thisBot := playerMap[botId]
	var selectedPlayer player
	found := false
	dist := math.Inf(1)

	for thisPlayerId, thisPlayer := range playerMap {
		if thisPlayerId != botId && !thisPlayer.isDead && thisPlayer.blobPosition.R < thisBot.blobPosition.R {
			distToPlayer := distance(thisPlayer.blobPosition.X, thisPlayer.blobPosition.Y, thisBot.blobPosition.X, thisBot.blobPosition.Y)
			if distToPlayer < dist {
				dist = distToPlayer
				selectedPlayer = thisPlayer
				found = true
			}
		}
	}

	return selectedPlayer.blobPosition, found
}

// nearestLargerBlob returns the position of the nearest blob that is living, larger than the given bot's blob, and within fleeRadius. It also returns a bool representing whether a larger blob was actually found.
func nearestLargerBlob(playerMap map[int64]player, botId int64) (posUpdate, bool) {
	thisBot := playerMap[botId]
	var selectedPlayer player
	found := false
	dist := math.Inf(1)

	for thisPlayerId, thisPlayer := range playerMap {
		if thisPlayerId != botId && !thisPlayer.isDead && thisPlayer.blobPosition.R > thisBot.blobPosition.R {
			distToPlayer := distance(thisPlayer.blobPosition.X, thisPlayer.blobPosition.Y, thisBot.blobPosition.X, thisBot.blobPosition.Y)
			if distToPlayer < dist && distToPlayer < fleeRadius {
				dist = distToPlayer
				selectedPlayer = thisPlayer
				found = true
			}
		}
	}

	return selectedPlayer.blobPosition, found
}
