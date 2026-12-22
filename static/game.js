// @ts-check
const pelletColors = ["limegreen", "deepskyblue", "orchid", "orange", "turquoise", "mediumpurple"]
const showTimerAtSeconds = 300
const gridSize = 50 // Width of each background grid square in world pixels
const maxWheelZoom = 1.5

const mainCanvas = /** @type {HTMLCanvasElement} */ (document.getElementById("maincanvas"))

mainCanvas.width = window.innerWidth
mainCanvas.height = window.innerHeight

const canvasContext = mainCanvas.getContext("2d")
if (!canvasContext) throw new Error("Unable to get 2d canvas context")

const roundTimer = document.getElementById("roundTimer")
if (!roundTimer) throw new Error("Unable to get round timer")

const leaderboardBox = document.getElementById("leaderboardBox")
if (!leaderboardBox) throw new Error("Unable to get leaderboard box")

const leaderboard = document.getElementById("leaderboard")
if (!leaderboard) throw new Error ("Unable to get leaderboard")

const startScreen = document.getElementById("startScreen")
if (!startScreen) throw new Error("Unable to get start screen")

const playButton = document.getElementById("play")
if (!playButton) throw new Error("Unable to get play button")

const nameInput = /** @type {HTMLInputElement | null} */ (document.getElementById("nameInput"))
if (!nameInput) throw new Error("Unable to get name input")
// Last set name is kept in user's local storage
nameInput.value = localStorage.getItem("name") ?? ""

const lastScore = document.getElementById("lastScore")
if (!lastScore) throw new Error("Unable to get last score")

const topScores = document.getElementById("topScores")
if (!topScores) throw new Error("Unable to get top scores")

const signIn = document.getElementById("signIn")
if (!signIn) throw new Error("Unable to get sign in link")

const account = document.getElementById("account")
if (!account) throw new Error("Unable to get account info")

const best = document.getElementById("best")
if (!best) throw new Error("Unable to get best score")

let mouseCoordX = window.innerWidth / 2
let mouseCoordY = window.innerHeight / 2

let wheelZoom = 1 // current wheel zoom (1 is normal view), updated when the user scrolls mouse wheel

/** @type {any} */
let latestUpdate = null

// Duration to smooth the movement animation for a single server update. Exceeds the length of a server tick in case network falls behind.
const glideMs = 60
// How long to wait for the game connection to open before trying again
const connectTimeoutMs = 3000

// drawnBlobs holds each blob's position from the last drawn frame. Uses ID as key for other blobs and .me for the client's blob.
/** @typedef {{ X: number, Y: number, R: number }} Pos */
/** @type {Record<string, Pos>} */
let drawnBlobs = {}

// glideFrom is a snapshot of drawnBlobs taken when an update arrives
/** @type {Record<string, Pos>} */
let glideFrom = {}
let glideStart = 0

// loadTopScores pulls the top 5 highest all-time scores from the DB for displaying.
const loadTopScores = async () => {
    const response = await fetch("/top-scores")
    if (!response.ok) return

    /** @type {{Name: string, Score: number}[]} */
    const entries = await response.json()
    const rows = entries.map(entry => {
        const row = document.createElement("li")
        row.textContent = `${entry.Name}: ${entry.Score}`
        return row
    })
    topScores.replaceChildren(...rows)
}
loadTopScores()

// loadAccount asks the server if this browser is signed in and shows the saved name and best score if so.
const loadAccount = async () => {
    const response = await fetch("/me")
    if (!response.ok) return

    /** @type {{SignedIn: boolean, Name: string, Best: number}} */
    const me = await response.json()
    if (!me.SignedIn) return

    signIn.hidden = true
    account.hidden = false
    best.textContent = String(me.Best)
    playButton.textContent = "Play"
    if (me.Name) nameInput.value = me.Name
}
loadAccount()

// lerp handles linear interpolation for the motion smoothing.
// returns the X/Y/R a fraction 't' of the way from 'from' to 'to'.
// If 'from' is undefined the blob just appeared or it's the first frame, just teleport to it (likely not noticeable).
/**
 * @param {Pos | undefined} from
 * @param {Pos} to
 * @param {number} t
 * @returns {Pos}
 */
const lerp = (from, to, t) => {
    if (from === undefined){
        return to
    } else {
        return {
            X: from.X + (to.X - from.X) * t,
            Y: from.Y + (to.Y - from.Y) * t,
            R: from.R + (to.R - from.R) * t
        }
    }
}

// zoomFor returns how many screen pixels one world pixel takes up for a blob of radius r.
// Scales with the window so every screen sees about the same area, and zooms out as the blob grows.
/** @param {number} r */
const zoomFor = (r) => {
    const windowScale = Math.max(window.innerWidth / 1920, window.innerHeight / 1080)
    return windowScale * Math.min(1, (64 / r) ** 0.4) * wheelZoom
}

/** @type {WebSocket | null} */
let currentSocket = null

const connect = () => {
    currentSocket?.close()

    latestUpdate = null
    drawnBlobs = {}

    // Instantiate WS conn with the server
    const protocol = location.protocol === "https:" ? "wss://" : "ws://"
    const socket = new WebSocket(protocol + location.host + "/ws?name=" + encodeURIComponent(nameInput.value))
    currentSocket = socket

    // Connections can hang without an error, start over if this one hasn't opened in time
    setTimeout(() => {
        if (socket.readyState === WebSocket.CONNECTING) {
            connect()
        }
    }, connectTimeoutMs)

    socket.addEventListener("message", (event) => {
        const msg = JSON.parse(event.data)
        // window.lastUpdate = msg, workaround for ts-check
        Object.assign(window, { lastUpdate: msg })

        // Display MM:SS timer when showTimerAtSeconds seconds remain in the round
        roundTimer.hidden = msg.RoundSecondsLeft > showTimerAtSeconds
        const minutes = String(Math.floor(msg.RoundSecondsLeft / 60)).padStart(2, "0")
        const seconds = String(msg.RoundSecondsLeft % 60).padStart(2, "0")
        roundTimer.textContent = `${minutes}:${seconds}`

        /** @type {{ Name: string, Mass: number}[]} */
        const leaders = msg.Leaderboard
        const rows = leaders.map(leader => {
            const entry = document.createElement("li")
            entry.textContent = `${leader.Name}: ${leader.Mass}`
            return entry
        })
        leaderboard.replaceChildren(...rows)

        // If player is dead, return to start screen
        if (msg.IsDead) {
            // Updates keep coming while dead, only load once per death
            if (startScreen.hidden) {
                loadTopScores()
                loadAccount()
            }

            startScreen.hidden = false
            lastScore.hidden = false
            lastScore.textContent = `Score: ${msg.Score}`
        }

        latestUpdate = msg

        glideFrom = drawnBlobs
        glideStart = performance.now()

        // Calculate offset based on what the server says:
        // Same formula as 'offsetX' in drawFrame(), but taken from the server's last sent position.
        // Blob trails the server slightly, so an offset based on the drawn position would aim a few pixels off.
        // Mouse's screen position - offset = mouse's world position = the target the server steers the blob towards
        const zoom = zoomFor(msg.PlayerPos.R)
        if (socket.readyState === WebSocket.OPEN) {
            socket.send(JSON.stringify({
                "X": Math.round(msg.PlayerPos.X + (mouseCoordX - window.innerWidth / 2) / zoom),
                "Y": Math.round(msg.PlayerPos.Y + (mouseCoordY - window.innerHeight / 2) / zoom)
            }))
        }
    })
}

playButton.addEventListener("click", () => {
    startScreen.hidden = true
    leaderboardBox.hidden = false
    localStorage.setItem("name", nameInput.value)
    connect()
})

// drawFrame uses the server's latest update to continuously draw new frames on the client between the actual server updates.
const drawFrame = () => {
    if (latestUpdate) {
        const msg = latestUpdate

        // Reset offset from previous frame's setTransform
        canvasContext.setTransform(1, 0, 0, 1, 0, 0)
        // Canvas covers entire page so top left is just (0, 0), clears the defined area
        // Clear is the one thing that shouldn't be translated, needs to cover the real screen
        canvasContext.clearRect(0, 0, mainCanvas.width, mainCanvas.height)

        const worldSize = msg.WorldSize

        const pellets = msg.Pellets
        // How far through the current 'glide' this frame is from 0 to 1. Time since latest update arrived / time per glide.
        const t = Math.min(1, (performance.now() - glideStart) / glideMs)

        /** @type {Record<string, Pos>} */
        const newDrawn = {}
        const playerPos = lerp(glideFrom.me, msg.PlayerPos, t)
        newDrawn.me = playerPos

        // For inner world, border and circle, translate canvas such that circle remains centered
        const midpointX = window.innerWidth / 2
        const midpointY = window.innerHeight / 2
        // Circle position now starts from playerPos.X + (center - playerPos.X) = center, same for Y, always centered
        // Border position now starts from center - playerPos.X, same for Y, same idea for outer map
        const zoom = zoomFor(playerPos.R)
        const offsetX = midpointX - playerPos.X * zoom
        const offsetY = midpointY - playerPos.Y * zoom
        canvasContext.setTransform(zoom, 0, 0, zoom, offsetX, offsetY)


        // Use different color for outside of map
        canvasContext.fillStyle = "#1e1e1e"
        canvasContext.fillRect(0, 0, worldSize, worldSize)

        // Drawing grid
        canvasContext.strokeStyle = "#333333"
        canvasContext.beginPath()
        for (let pos = gridSize; pos < worldSize; pos += gridSize) {
            // Vertical line
            canvasContext.moveTo(pos, 0)
            canvasContext.lineTo(pos, worldSize)
            // Horizontal line
            canvasContext.moveTo(0, pos)
            canvasContext.lineTo(worldSize, pos)
        }
        canvasContext.stroke()

        // World border
        canvasContext.strokeStyle = "white"
        canvasContext.strokeRect(0, 0, worldSize, worldSize)

        // Pellets
        Object.values(pellets).forEach(pellet => {
            canvasContext.beginPath()
            canvasContext.arc(pellet.X, pellet.Y, 10 * Math.sqrt(pellet.Mass), 0, 2 * Math.PI)
            canvasContext.fillStyle = pelletColors[pellet.Id % pelletColors.length]
            canvasContext.fill()
        })

        // All players
        canvasContext.fillStyle = "yellow"
        Object.entries(msg.AllBlobs).forEach(([id, blob]) => {
            const lerpPos = lerp(glideFrom[id], blob, t)
            newDrawn[id] = lerpPos

            canvasContext.beginPath()
            canvasContext.arc(lerpPos.X, lerpPos.Y, lerpPos.R, 0, 2 * Math.PI)
            canvasContext.fill()
        })

        // Skip drawing this player's circle if they are dead
        if (!msg.IsDead) {
            // Drawing/filling this client's circle
            canvasContext.beginPath()
            canvasContext.fillStyle = "red"
            // Arc only traces the path, need .fill() to actually color the path
            canvasContext.arc(playerPos.X, playerPos.Y, playerPos.R, 0, 2 * Math.PI)
            canvasContext.fill()
        }

        // Must use JS to style blob names because entire canvas is one HTML element.
        canvasContext.textAlign = "center"
        canvasContext.textBaseline = "middle"
        canvasContext.fillStyle = "white"
        canvasContext.strokeStyle = "black"
        canvasContext.lineWidth = 3
        canvasContext.lineJoin = "round"

        // Fetches the blob position for each blob, determines a font size, and draws each blob's name over it
        Object.entries(msg.AllBlobs).forEach(([id, blob]) => {
            const pos = newDrawn[id]

            // 0.35 is arbitrary
            let fontSize = pos.R * 0.35
            canvasContext.font = `bold ${fontSize}px sans-serif`

            // Asks how wide the name would be in this font
            const textWidth = canvasContext.measureText(blob.Name).width
            // Max width is 90% of the blob's width (R * 1.8) / (R * 2) = 0.9
            const maxWidth = pos.R * 1.8
            // If text is too wide, shrink the font, but keep it at least 14px
            if (textWidth > maxWidth) {
                // maxWidth / textWidth ratio keeps font sizes on large blobs reasonably sized
                fontSize = Math.max(14, fontSize * maxWidth / textWidth)
                canvasContext.font = `bold ${fontSize}px sans-serif`
            }

            canvasContext.strokeText(blob.Name, pos.X, pos.Y)
            canvasContext.fillText(blob.Name, pos.X, pos.Y)
        })
        // Reset lineWidth so next frame's border is still drawn at 1 px
        canvasContext.lineWidth = 1

        // Save where everything was drawn this frame.
        // Next update will use drawnBlobs as the starting point of the glide (glideFrom).
        drawnBlobs = newDrawn
    }
    requestAnimationFrame(drawFrame)
}

// Kicks off the motion smoothing loop
requestAnimationFrame(drawFrame)

// Update coord vars used for map coords translation when mouse moves
window.addEventListener("mousemove", (event) => {
    mouseCoordX = event.clientX
    mouseCoordY = event.clientY
})

window.addEventListener("wheel", (event) => {
    wheelZoom = Math.min(maxWheelZoom, Math.max(1, wheelZoom - event.deltaY * 0.001))
})