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
		}
		pelletMap[i] = thisPellet
	}
	log.Println("Created pelletMap")
}

// eatPellets eats any pellets within a blob's radius by removing them from the map and growing the blob's mass by 1 per pellet, up to maxPlayerMass.
// It returns the number of pellets eaten so the same amount can be respawned.
func eatPellets(p *player) int {
	pelletsEaten := 0

	for pelletId, thisPellet := range pelletMap {
		dist := distance(p.blobPosition.X, p.blobPosition.Y, thisPellet.X, thisPellet.Y)

		if dist < float64(p.blobPosition.R) {
			delete(pelletMap, pelletId)
			p.mass = min(p.mass+1, maxPlayerMass)
			p.score += 1
			p.blobPosition.R = radiusFor(p.mass)
			pelletsEaten += 1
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
		}
		pelletMap[nextPelletId] = nextPellet
		nextPelletId += 1
	}

	return nextPelletId
}
