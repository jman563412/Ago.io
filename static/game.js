// @ts-check
const pelletRadius = 15
const showTimerAtSeconds = 300

const mainCanvas = /** @type {HTMLCanvasElement} */ (document.getElementById("maincanvas"))

mainCanvas.width = window.innerWidth
mainCanvas.height = window.innerHeight

const canvasContext = mainCanvas.getContext("2d")
if (!canvasContext) throw new Error("Unable to get 2d canvas context")

const restartButton = document.getElementById("restart")
if (!restartButton) throw new Error("Unable to get restart button")
// Reload the page to restart the connection loop
restartButton.addEventListener("click", (event) => location.reload())

const roundTimer = document.getElementById("roundTimer")
if (!roundTimer) throw new Error("Unable to get round timer")

const leaderboard = document.getElementById("leaderboard")
if (!leaderboard) throw new Error ("Unable to get leaderboard")

let mouseCoordX = window.innerWidth / 2
let mouseCoordY = window.innerHeight / 2

/** @type {any} */
let latestUpdate = null

// Instantiate WS conn with the server
const protocol = location.protocol === "https:" ? "wss://" : "ws://"
const socket = new WebSocket(protocol + location.host + "/ws")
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
    
    // If player is dead, show restart button
    if (msg.IsDead) {
        restartButton.hidden = false
    }

    latestUpdate = msg

    // Calculate offset based on what the server says:
    // Same formula as 'offsetX' in drawFrame(), but taken from the server's last sent position.
    // Mouse's screen position - offset = mouse's world position = the target the server steers the blob towards
    const serverOffsetX = window.innerWidth / 2 - msg.PlayerPos.X
    const serverOffsetY = window.innerHeight / 2 - msg.PlayerPos.Y
    if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({
            "X": Math.round(mouseCoordX - serverOffsetX),
            "Y": Math.round(mouseCoordY - serverOffsetY)
        }))
    }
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
        const playerPos = msg.PlayerPos

        // For inner world, border and circle, translate canvas such that circle remains centered
        const midpointX = window.innerWidth / 2
        const midpointY = window.innerHeight / 2
        // Circle position now starts from playerPos.X + (center - playerPos.X) = center, same for Y, always centered
        // Border position now starts from center - playerPos.X, same for Y, same idea for outer map
        const offsetX = midpointX - playerPos.X
        const offsetY = midpointY - playerPos.Y
        canvasContext.setTransform(1, 0, 0, 1, offsetX, offsetY)


        // Use different color for outside of map
        canvasContext.fillStyle = "#1e1e1e"
        canvasContext.fillRect(0, 0, worldSize, worldSize)

        // World border
        canvasContext.strokeStyle = "white"
        canvasContext.strokeRect(0, 0, worldSize, worldSize)

        // Pellets
        canvasContext.fillStyle = "grey"
        Object.values(pellets).forEach(pellet => {
            canvasContext.beginPath()
            canvasContext.arc(pellet.X, pellet.Y, pelletRadius, 0, 2 * Math.PI)
            canvasContext.fill()
        })

        // All players
        canvasContext.fillStyle = "yellow"
        Object.values(msg.AllBlobs).forEach(blob => {
            canvasContext.beginPath()
            canvasContext.arc(blob.X, blob.Y, blob.R, 0, 2 * Math.PI)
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