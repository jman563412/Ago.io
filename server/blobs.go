package main

import (
	"math"
	"time"
)

// stepSizeFor returns the distance a blob of radius r moves per tick. The step size shrinks as the blob grows.
func stepSizeFor(r int) float64 {
	return stepSize * math.Sqrt(float64(initialPlayerRadius)/float64(r))
}

// newPiece returns a piece with the given position and mass and a new unique ID.
func newPiece(position posUpdate, mass float64) piece {
	return piece{
		id:       counter.Add(1),
		position: position,
		mass:     mass,
	}
}

// splitPieces updates a player's pieces list during a split.
// For each piece having a mass of at least minSplitMass, that piece's mass is halved, the new half launches from the old half's position toward the cursor.
// The split halves are unable to merge until mergeDelay has passed.
// Only up to maxPieces pieces are allowed.
func splitPieces(p *player) {
	newHalves := []piece{}

	mergeAt := time.Now().Add(mergeDelay)

	for i := range p.pieces {
		if len(p.pieces)+len(newHalves) >= maxPieces {
			break
		}

		thisPiece := &p.pieces[i]
		if thisPiece.mass < minSplitMass {
			continue
		}

		thisPiece.mergeAt = mergeAt
		thisPiece.mass /= 2
		thisPiece.position.R = radiusFor(thisPiece.mass)

		xDist := float64(p.cursorTarget.X - thisPiece.position.X)
		yDist := float64(p.cursorTarget.Y - thisPiece.position.Y)
		dist := math.Hypot(xDist, yDist)
		if dist == 0 {
			xDist = 1
			dist = 1
		}

		newHalf := newPiece(thisPiece.position, thisPiece.mass)
		newHalf.mergeAt = mergeAt

		distToTravel := float64(thisPiece.position.R*2 + launchDistance)

		// launchX/launchY is distance left to fly (not speed)
		newHalf.launchX = xDist / dist * distToTravel
		newHalf.launchY = yDist / dist * distToTravel

		newHalves = append(newHalves, newHalf)
	}

	p.pieces = append(p.pieces, newHalves...)
}

// launchPiece moves a piece by launchRate of its remaining launch distance. This does nothing to a piece that isn't launching.
func launchPiece(p *piece) {
	moveX := p.launchX * launchRate
	moveY := p.launchY * launchRate

	p.position.X += int(math.Round(moveX))
	p.position.Y += int(math.Round(moveY))
	clampPlayerBlob(&p.position)

	p.launchX -= moveX
	p.launchY -= moveY
}

// pushApart pushes each overlapping player piece apart by half of the overlap, up to maxPush.
// Pieces that are still launching or ready to merge are skipped.
func pushApart(p *player) {
	for i := range p.pieces {
		for j := i + 1; j < len(p.pieces); j++ {
			a := &p.pieces[i]
			b := &p.pieces[j]

			// Skip pieces that are still flying
			if math.Hypot(a.launchX, a.launchY) > launchDoneDistance || math.Hypot(b.launchX, b.launchY) > launchDoneDistance {
				continue
			}

			if canMerge(*a, *b) {
				continue
			}

			xDist := float64(b.position.X - a.position.X)
			yDist := float64(b.position.Y - a.position.Y)
			dist := math.Hypot(xDist, yDist)
			overlap := float64(a.position.R+b.position.R) - dist
			if overlap <= 0 {
				continue
			}

			if dist == 0 {
				xDist = 1
				dist = 1
			}

			// maxPush prevents a huge overlap from being corrected in one jump
			push := min(overlap/2, maxPush)
			pushX := int(math.Round(xDist / dist * push))
			pushY := int(math.Round(yDist / dist * push))

			a.position.X -= pushX
			a.position.Y -= pushY
			b.position.X += pushX
			b.position.Y += pushY
			clampPlayerBlob(&a.position)
			clampPlayerBlob(&b.position)
		}
	}
}

// canMerge returns whether both pieces have passed their mergeAt time.
func canMerge(a, b piece) bool {
	now := time.Now()
	return now.After(a.mergeAt) && now.After(b.mergeAt)
}

// mergePieces combines 2 pieces that can merge once larger covers smaller's center. Larger one gains the mass, up to maxPlayerMass.
func mergePieces(p *player) {
	remaining := []piece{}

	for _, thisPiece := range p.pieces {
		merged := false

		for i := range remaining {
			other := &remaining[i]
			dist := distance(thisPiece.position.X, thisPiece.position.Y, other.position.X, other.position.Y)

			// Once the split piece has passed the merge timer and the dist check (larger piece must cover smaller's center), it can merge.
			if canMerge(thisPiece, *other) && dist < float64(max(thisPiece.position.R, other.position.R)) {
				combinedMass := min(thisPiece.mass+other.mass, maxPlayerMass)
				if thisPiece.mass > other.mass {
					// merged piece keeps the larger piece's position and ID
					*other = thisPiece
				}
				other.mass = combinedMass
				other.position.R = radiusFor(combinedMass)
				merged = true
				break
			}
		}

		if !merged {
			remaining = append(remaining, thisPiece)
		}
	}

	p.pieces = remaining
}

// moveBlob returns a player's blob position after one step toward its cursor target and clamps it within the world borders.
// If the target is closer than one step, the blob snaps to it.
func moveBlob(p piece, target posUpdate) posUpdate {
	xDist := target.X - p.position.X
	yDist := target.Y - p.position.Y
	dist := math.Hypot(float64(xDist), float64(yDist))

	var thisPlayerBlob posUpdate

	step := stepSizeFor(p.position.R)

	if dist < step {
		thisPlayerBlob = posUpdate{
			target.X,
			target.Y,
			p.position.R,
		}
	} else {
		stepsToCursor := dist / step
		thisPlayerBlob = posUpdate{
			p.position.X + int(math.Round(float64(xDist)/stepsToCursor)),
			p.position.Y + int(math.Round(float64(yDist)/stepsToCursor)),
			p.position.R,
		}
	}
	clampPlayerBlob(&thisPlayerBlob)

	return thisPlayerBlob
}

// clampPlayerBlob keeps playerBlob's X and Y within [margin, worldSize - margin] to prevent traveling outside the map.
func clampPlayerBlob(playerBlob *posUpdate) {
	margin := playerBlob.R / 2
	playerBlob.X = max(margin, min(worldSize-margin, playerBlob.X))
	playerBlob.Y = max(margin, min(worldSize-margin, playerBlob.Y))
}

// eatPlayers removes a piece from the player's pieces list when a bigger living piece's radius covers its center.
// The eater piece gains the mass of the prey piece, up to maxPlayerMass.
// Player's score is saved when the player dies (when all of their pieces are eaten).
func eatPlayers(playerMap map[int64]player) {
	for eaterId := range playerMap {
		for preyId := range playerMap {
			thisEater := playerMap[eaterId]
			thisPrey := playerMap[preyId]

			if preyId == eaterId || thisEater.isDead || thisPrey.isDead {
				continue
			}

			for i := range thisEater.pieces {
				eaterPiece := &thisEater.pieces[i]
				uneaten := []piece{}

				for _, preyPiece := range thisPrey.pieces {
					dist := distance(eaterPiece.position.X, eaterPiece.position.Y, preyPiece.position.X, preyPiece.position.Y)

					if eaterPiece.position.R > preyPiece.position.R && dist < float64(eaterPiece.position.R) {
						eaterPiece.mass = min(eaterPiece.mass+preyPiece.mass, maxPlayerMass)
						eaterPiece.position.R = radiusFor(eaterPiece.mass)
						thisEater.score += preyPiece.mass
					} else {
						uneaten = append(uneaten, preyPiece)
					}
				}

				if len(uneaten) == 0 {
					finishLife(thisPrey)
					thisPrey.isDead = true
					break
				}
				thisPrey.pieces = uneaten
			}

			playerMap[eaterId] = thisEater
			playerMap[preyId] = thisPrey
		}
	}
}

// decayBlobs shrinks each living blob with a mass higher than decayStartMass by decayPercent of its mass (but never below decayStartMass).
func decayBlobs(playerMap map[int64]player) {
	for _, player := range playerMap {
		if player.isDead {
			continue
		}

		for i := range player.pieces {
			thisPiece := &player.pieces[i]
			if thisPiece.mass > decayStartMass {
				massLoss := thisPiece.mass * decayPercent
				thisPiece.mass = max(decayStartMass, thisPiece.mass-massLoss)
				thisPiece.position.R = radiusFor(thisPiece.mass)
			}
		}
	}
}

// cameraFor returns the average position of the player's pieces, with R as the sum of the radii.
func cameraFor(p player) posUpdate {
	camera := posUpdate{}
	for _, thisPiece := range p.pieces {
		camera.X += thisPiece.position.X
		camera.Y += thisPiece.position.Y
		camera.R += thisPiece.position.R
	}

	camera.X /= len(p.pieces)
	camera.Y /= len(p.pieces)
	return camera
}

// viewDistanceFor returns how far from the camera to send pellets/blobs. It's at least viewDistance and scales with the client zoom.
// This must have the opposite logic of zoomFor in game.js. This widens the view instead of shrinking.
func viewDistanceFor(r int) float64 {
	return max(viewDistance, 1000*math.Pow(float64(r)/64, 0.4))
}

// totalMass returns the combined mass of all player pieces
func totalMass(p player) float64 {
	total := 0.0
	for _, thisPiece := range p.pieces {
		total += thisPiece.mass
	}
	return total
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
