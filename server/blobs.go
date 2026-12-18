package main

import "math"

// stepSizeFor returns the distance a blob of radius r moves per tick. The step size shrinks as the blob grows.
func stepSizeFor(r int) float64 {
	return stepSize * math.Sqrt(float64(initialPlayerRadius)/float64(r))
}

// moveBlob returns a player's blob position after one step toward its cursor target and clamps it within the world borders.
// If the target is closer than one step, the blob snaps to it.
func moveBlob(p player) posUpdate {
	xDist := p.cursorTarget.X - p.blobPosition.X
	yDist := p.cursorTarget.Y - p.blobPosition.Y
	// Get the distance using pythagorean
	dist := math.Hypot(float64(xDist), float64(yDist))

	var thisPlayerBlob posUpdate

	step := stepSizeFor(p.blobPosition.R)

	// If distance is below threshold for step size, just snap blob to client cursor
	if dist < step {
		thisPlayerBlob = posUpdate{
			p.cursorTarget.X,
			p.cursorTarget.Y,
			p.blobPosition.R,
		}
	} else {
		// The trip is this many steps long
		stepsToCursor := dist / step
		thisPlayerBlob = posUpdate{
			p.blobPosition.X + int(math.Round(float64(xDist)/stepsToCursor)),
			p.blobPosition.Y + int(math.Round(float64(yDist)/stepsToCursor)),
			p.blobPosition.R,
		}
	}
	clampPlayerBlob(&thisPlayerBlob)

	return thisPlayerBlob
}

// clampPlayerBlob keeps playerBlob's X and Y within [0, worldSize] to prevent traveling outside the map.
func clampPlayerBlob(playerBlob *posUpdate) {
	if playerBlob.X < 0 {
		playerBlob.X = 0
	} else if playerBlob.X > worldSize {
		playerBlob.X = worldSize
	}

	if playerBlob.Y < 0 {
		playerBlob.Y = 0
	} else if playerBlob.Y > worldSize {
		playerBlob.Y = worldSize
	}
}

// eatPlayers marks a player dead by updating their state when a bigger living blob's radius covers its center.
// The eater gains the mass of the prey, up to maxPlayerMass.
// Player's score is saved on death.
func eatPlayers(playerMap map[int64]player) {
	// Larger playerBlob eats smaller playerBlob
	for eaterId := range playerMap {
		for preyId := range playerMap {
			thisEater := playerMap[eaterId]
			thisPrey := playerMap[preyId]

			// A blob can't eat itself, skip dead players
			if preyId == eaterId || thisEater.isDead || thisPrey.isDead {
				continue
			}

			// If blob 1's radius is larger than blob 2's radius
			if thisEater.blobPosition.R > thisPrey.blobPosition.R {
				dist := distance(thisEater.blobPosition.X, thisEater.blobPosition.Y, thisPrey.blobPosition.X, thisPrey.blobPosition.Y)

				// AND if distance between blob 1 and blob 2 is less than blob 1's radius, eat it
				if dist < float64(thisEater.blobPosition.R) {
					finishLife(thisPrey)
					thisPrey.isDead = true

					// Eater gains prey's mass up to maxPlayerMass
					thisEater.mass = min(thisEater.mass+thisPrey.mass, maxPlayerMass)
					thisEater.score += thisPrey.mass
					thisEater.blobPosition.R = radiusFor(thisEater.mass)

					playerMap[eaterId] = thisEater
					playerMap[preyId] = thisPrey
				}
			}
		}
	}
}

// decayBlobs shrinks each living blob with a mass higher than decayStartMass by decayPercent of its mass (but never below decayStartMass).
func decayBlobs(playerMap map[int64]player) {
	for playerId, player := range playerMap {
		if !player.isDead {
			if player.mass > decayStartMass {
				massLoss := player.mass * decayPercent
				player.mass = max(decayStartMass, player.mass-massLoss)
				player.blobPosition.R = radiusFor(player.mass)
				playerMap[playerId] = player
			}
		}
	}
}

// distance returns the distance between (x1, y1) and (x2, y2) using pythagorean.
func distance(x1, y1, x2, y2 int) float64 {
	xDist := x2 - x1
	yDist := y2 - y1
	return math.Hypot(float64(xDist), float64(yDist))
}

// radiusFor calculates the new radius for a blob given the mass and returns it.
func radiusFor(mass float64) int {
	// In agoio we treat area as 'mass'.
	// Below formula is just area formula (area = pi * r^2) with pi dropped and / 100, solved for r.
	// ^ This scales down the growth of r as pellets are eaten to match previous behavior. As blob mass increases the growth rate of r slows.
	return int(math.Round(10 * math.Sqrt(mass)))
}
