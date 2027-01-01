package main

import (
	"log"
	"math/rand"
)

var pelletMap = make(map[int]pellet)

// initializePelletMap fills pelletMap with pelletCount pellets at random positions. ID values are just assigned consecutively from 0.
func initializePelletMap() {
	for i := range pelletCount {
		thisPellet := pellet{
			i,
			rand.Intn(worldSize),
			rand.Intn(worldSize),
			rand.Intn(maxPelletMass) + 1,
		}
		pelletMap[i] = thisPellet
	}
	log.Println("Created pelletMap")
}

// eatPellets eats any pellets within a blob's radius by removing them from the map and growing the blob's mass by the mass of that pellet, up to maxPlayerMass.
// It returns the number of pellets eaten so the same amount can be respawned.
func eatPellets(p *player) int {
	pelletsEaten := 0

	for pelletId, thisPellet := range pelletMap {
		for i := range p.pieces {
			thisPiece := &p.pieces[i]
			dist := distance(thisPiece.position.X, thisPiece.position.Y, thisPellet.X, thisPellet.Y)

			if dist < float64(thisPiece.position.R) {
				delete(pelletMap, pelletId)
				thisPiece.mass = min(thisPiece.mass+float64(thisPellet.Mass), maxPlayerMass)
				thisPiece.position.R = radiusFor(thisPiece.mass)
				p.score += float64(thisPellet.Mass)
				pelletsEaten += 1
				break
			}
		}
	}

	return pelletsEaten
}

// respawnPellets adds pelletsEaten new pellets at random positions starting at ID nextPelletId and returns the next unused ID.
func respawnPellets(pelletsEaten, nextPelletId int) int {
	for range pelletsEaten {
		nextPellet := pellet{
			nextPelletId,
			rand.Intn(worldSize),
			rand.Intn(worldSize),
			rand.Intn(maxPelletMass) + 1,
		}
		pelletMap[nextPelletId] = nextPellet
		nextPelletId += 1
	}

	return nextPelletId
}
