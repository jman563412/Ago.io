package main

import (
	"log"
	"maps"
	"math"
	"math/rand"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const worldSize = 2000
const pelletCount = 50
const initialPlayerRadius = 50
const decayPercent = 0.01                                                 // Percent of blob mass that is lost per second after exceeding decayStartMass
const initialPlayerMass = initialPlayerRadius * initialPlayerRadius / 100 // Starting mass of a new blob, (radiusFor(50 * 50 / 100 = 25) currently gives an R of 50)
const decayStartMass = 100                                                // Threshold where mass decay starts (radiusFor(100) gives an R of 100)
const maxPlayerMass = 900                                                 // Maximum mass a blob can reach (radiusFor(900) gives an R of 300)
const roundDuration = 15 * time.Minute                                    // Each round is 15 mins
const botCount = 3                                                        // Bots when the bot condition is triggered
const minHumans = 2                                                       // Minimum number of human players for the bots to be removed
const fleeRadius = 400                                                    // Bot only runs from larger blobs that are within this many pixels
var botsDisabled = os.Getenv("NO_BOTS") == "1"                            // Env var for toggling bots, disabled during tests

// Initial threshold for snapping to cursor. Also used to scale down the new step sizes as blobs grow.
const stepSize = 5.0

// Client ID generator
var counter atomic.Int64

// Used by handlers to send client conn updates to ticker loop
var tickerInputChan = make(chan ClientMsg)

var wsUpgrader = websocket.Upgrader{}

type pellet struct {
	Id,
	X,
	Y int
}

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

type player struct {
	cursorTarget,
	blobPosition posUpdate
	mass        float64
	isDead      bool
	isBot       bool
	wanderUntil time.Time
}

type posUpdate struct {
	X,
	Y,
	R int
}

type ClientUpdate struct {
	Pellets          map[int]pellet
	PlayerPos        posUpdate
	AllBlobs         map[int64]posUpdate
	IsDead           bool
	RoundSecondsLeft int
}

type ClientMsg struct {
	id         int64
	isJoining  bool
	isLeaving  bool
	updateChan chan ClientUpdate
	cursorPos  posUpdate
}

func main() {
	initializePelletMap()

	fileServer := http.FileServer(http.Dir("./static"))
	http.Handle("/", fileServer)
	http.HandleFunc("/ws", wsHandler)

	go GameTickerLoop(tickerInputChan)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8090"
	}
	err := http.ListenAndServe(":"+port, nil)
	if err != nil {
		log.Fatalf("Server error: %s", err)
	}
}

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

			// Avoid data race from concurrent pelletmap deletes and writes to clients by just giving clients a copy
			pelletMapCopy := make(map[int]pellet)
			maps.Copy(pelletMapCopy, pelletMap)

			AllBlobs := buildBlobsMap(playerMap)

			roundSecondsLeft := int(time.Until(roundEndsAt).Seconds())

			sendPlayerUpdates(playerMap, updateChansMap, pelletMapCopy, AllBlobs, roundSecondsLeft)
		case <-decayTicker.C:
			decayBlobs(playerMap)
		case <-roundTicker.C:
			resetRound(playerMap)
			roundEndsAt = time.Now().Add(roundDuration)
		}
	}
}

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

// handleClientMsg applies a ClientMsg to the game state.
// A join msg adds the player at a random position, a leave msg removes the player and closes their update channel. Anything else updates the player's cursor target.
func handleClientMsg(msg ClientMsg, playerMap map[int64]player, updateChansMap map[int64]chan ClientUpdate) {
	if msg.isJoining {
		updateChansMap[msg.id] = msg.updateChan
		initialPos := randomSpawn()
		playerMap[msg.id] = player{
			cursorTarget: initialPos,
			blobPosition: initialPos,
			mass:         initialPlayerMass,
		}
		log.Println("Ticker Loop chans map has ", len(updateChansMap), " players remaining")
	} else if msg.isLeaving {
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

// eatPellets eats any pellets within a blob's radius by removing them from the map and growing the blob's mass by 1 per pellet, up to maxPlayerMass.
// It returns the number of pellets eaten so the same amount can be respawned.
func eatPellets(p *player) int {
	pelletsEaten := 0

	for pelletId, thisPellet := range pelletMap {
		dist := distance(p.blobPosition.X, p.blobPosition.Y, thisPellet.X, thisPellet.Y)

		if dist < float64(p.blobPosition.R) {
			delete(pelletMap, pelletId)
			p.mass = min(p.mass+1, maxPlayerMass)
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

// eatPlayers marks a player dead by updating their state when a bigger living blob's radius covers its center.
// The eater gains the mass of the prey, up to maxPlayerMass.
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
					thisPrey.isDead = true

					// Eater gains prey's mass up to maxPlayerMass
					thisEater.mass = min(thisEater.mass+thisPrey.mass, maxPlayerMass)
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

// buildBlobsMap builds and returns the map of every living player's position for client updates, keyed by player ID.
func buildBlobsMap(playerMap map[int64]player) map[int64]posUpdate {
	AllBlobs := make(map[int64]posUpdate)
	for playerId, player := range playerMap {

		// Dead players aren't drawn for anyone so they're omitted from AllBlobs in the clients' updates
		if player.isDead {
			continue
		}

		thisPosUpdate := posUpdate{
			player.blobPosition.X,
			player.blobPosition.Y,
			player.blobPosition.R,
		}
		AllBlobs[playerId] = thisPosUpdate
	}

	return AllBlobs
}

// sendPlayerUpdates sends each player a ClientUpdate on their respective update channel.
// If a player's channel is full, the update is dropped instead of blocking the loop.
func sendPlayerUpdates(playerMap map[int64]player, updateChansMap map[int64]chan ClientUpdate, pelletMapCopy map[int]pellet, allBlobs map[int64]posUpdate, roundSecondsLeft int) {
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
		}

		thisPlayerChan := updateChansMap[playerId]
		select {
		case thisPlayerChan <- thisClientUpdate:

		default:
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

// distance returns the distance between (x1, y1) and (x2, y2) using pythagorean.
func distance(x1, y1, x2, y2 int) float64 {
	xDist := x2 - x1
	yDist := y2 - y1
	return math.Hypot(float64(xDist), float64(yDist))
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
	for playerId, player := range playerMap {
		if !player.isDead {
			newPosUpdate := randomSpawn()
			player.blobPosition = newPosUpdate
			player.cursorTarget = newPosUpdate
			player.mass = initialPlayerMass
			playerMap[playerId] = player
		}
	}
}

// syncBots clears bots if there are no players or >= minHumans players. Else it adds botCount bots to the map.
func syncBots(playerMap map[int64]player, humans int) {
	// Remove bots if there are no players or at least minHumans players
	if humans == 0 || humans >= minHumans || botsDisabled {
		for playerId, player := range playerMap {
			if player.isBot {
				delete(playerMap, playerId)
			}
		}
	} else {
		currentBotsCount := 0
		// Respawns any dead bots already existing in the player map
		for playerId, thisPlayer := range playerMap {
			if thisPlayer.isBot {
				currentBotsCount += 1

				// Eaten bots respawn immediately, no restart button
				if thisPlayer.isDead {
					botPos := randomSpawn()
					playerMap[playerId] = player{
						cursorTarget: botPos,
						blobPosition: botPos,
						mass:         initialPlayerMass,
						isBot:        true,
					}
				}
			}
		}

		// Spawns any new bots if necessary to match botCount.
		for range botCount - currentBotsCount {
			botId := counter.Add(1)
			botPos := randomSpawn()

			newBot := player{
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

			// Update cursorTarget to current blob position + 1000 px in the chosen direction
			thisPlayer.cursorTarget.X = thisPlayer.blobPosition.X + int(math.Cos(angle)*1000)
			thisPlayer.cursorTarget.Y = thisPlayer.blobPosition.Y + int(math.Sin(angle)*1000)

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

// radiusFor calculates the new radius for a blob given the mass and returns it.
func radiusFor(mass float64) int {
	// In agoio we treat area as 'mass'.
	// Below formula is just area formula (area = pi * r^2) with pi dropped and / 100, solved for r.
	// ^ This scales down the growth of r as pellets are eaten to match previous behavior. As blob mass increases the growth rate of r slows.
	return int(math.Round(10 * math.Sqrt(mass)))
}
