// @ts-check
const pelletColors = ["limegreen", "deepskyblue", "orchid", "orange", "turquoise", "mediumpurple"]
// blobColors must match the blobColorCount on the server
const blobColors = ["red", "yellow", "royalblue", "hotpink", "darkorange", "mediumseagreen", "blueviolet", "turquoise"]
const showTimerAtSeconds = 300
const gridSize = 50 // Width of each background grid square in world pixels
const maxWheelZoom = 1.5

const mainCanvas = /** @type {HTMLCanvasElement} */ (document.getElementById("maincanvas"))

const resizeCanvas = () => {
    mainCanvas.width = window.innerWidth
    mainCanvas.height = window.innerHeight
}
resizeCanvas()
window.addEventListener("resize", resizeCanvas)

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
nameInput.value = localStorage.getItem("name") ?? ""

const colorPicker = document.getElementById("colorPicker")
if (!colorPicker) throw new Error("Unable to get color picker")

let myColor = Number(localStorage.getItem("color") ?? 0)
if (!blobColors[myColor]) myColor = 0
const swatches = blobColors.map((color, i) => {
    const swatch = document.createElement("button")
    swatch.style.backgroundColor = color
    swatch.title = color
    swatch.classList.toggle("selected", i === myColor)
    swatch.addEventListener("click", () => {
        swatches[myColor].classList.remove("selected")
        myColor = i
        swatch.classList.add("selected")
        localStorage.setItem("color", String(i))
    })
    return swatch
})
colorPicker.replaceChildren(...swatches)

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

// How long an eaten pellet stays on screen, so the blob can be seen rolling over it
const swallowMs = 150
/** @typedef {{ Id: number, X: number, Y: number, Mass: number }} Pellet */
/** @type {{ pellet: Pellet, eatenAt: number }[]} */
let eatenPellets = []

// pelletsToDraw returns the pellets from the latest update plus the ones that were just eaten.
/** @returns {Pellet[]} */
const pelletsToDraw = () => {
    eatenPellets = eatenPellets.filter(eaten => performance.now() - eaten.eatenAt < swallowMs)
    return [...Object.values(latestUpdate.Pellets), ...eatenPellets.map(eaten => eaten.pellet)]

}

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
// Also scales with the scroll wheel.
/** @param {number} r */
const zoomFor = (r) => {
    const windowScale = Math.max(window.innerWidth / 1920, window.innerHeight / 1080)
    return windowScale * Math.min(1, (64 / r) ** 0.4) * wheelZoom
}

let splitPressed = false

/** @type {WebSocket | null} */
let currentSocket = null

const connect = () => {
    currentSocket?.close()

    latestUpdate = null
    drawnBlobs = {}

    const protocol = location.protocol === "https:" ? "wss://" : "ws://"
    const socket = new WebSocket(protocol + location.host + "/ws?name=" + encodeURIComponent(nameInput.value) + "&color=" + myColor)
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

        // Pellets that were in the last update but aren't in this one
        Object.values(latestUpdate?.Pellets ?? {}).forEach(pellet => {
            if (!msg.Pellets[pellet.Id]) {
                eatenPellets.push({ pellet, eatenAt: performance.now()})
            }
        })

        latestUpdate = msg

        glideFrom = drawnBlobs
        glideStart = performance.now()

        // Blob trails the server slightly, so an offset based on the drawn position would aim a few pixels off.
        // blob position + (mouse - center) / zoom = mouse's world position = the target the server steers the blob towards
        const zoom = zoomFor(msg.PlayerPos.R)
        if (socket.readyState === WebSocket.OPEN) {
            socket.send(JSON.stringify({
                "X": Math.round(msg.PlayerPos.X + (mouseCoordX - window.innerWidth / 2) / zoom),
                "Y": Math.round(msg.PlayerPos.Y + (mouseCoordY - window.innerHeight / 2) / zoom),
                "Split": splitPressed,
            }))
            splitPressed = false
        }
    })
}

playButton.addEventListener("click", () => {
    startScreen.hidden = true
    leaderboardBox.hidden = false
    localStorage.setItem("name", nameInput.value)
    connect()
})

const dots = 40
/** @type {number[]} */
const jiggle = Array(dots).fill(0) // how far each dot is pushed in or out
/**
 * @param {Pos} pos
 * @param {number} worldSize
 * @param {Pos[]} things
 */
const drawBlob = (pos, worldSize, things) => {
    // only what's close enough to touch, and not the blob itself
    const touching = things.filter(thing =>
        Math.hypot(thing.X - pos.X, thing.Y - pos.Y) < thing.R + pos.R + 10 &&
        !(thing.X === pos.X && thing.Y === pos.Y)
    )

    // bigger blobs get more dots, so pellets can't slip between them
    const perDot = Math.max(1, Math.round(pos.R / 50))
    const count = dots * perDot

    // first pass: where each dot goes
    const points = Array.from({ length: count }, (_, i) => {
        const angle = i / count * 2 * Math.PI // a full turn is 2 * PI
        const dot = Math.floor(i / perDot)
        const between = i / perDot - dot
        const push = jiggle[dot] * (1 - between) + jiggle[(dot + 1) % dots] * between

        let r = pos.R + push
        for (const thing of touching) {
            // thing.R - distance = how deep the dot is in the thing, pos.R - r = how deep it is in this blob
            while (r > 0 && thing.R - Math.hypot(pos.X + Math.cos(angle) * r - thing.X, pos.Y + Math.sin(angle) * r - thing.Y) > pos.R - r) {
                r -= 1
            }
        }

        return {
            x: Math.max(0, Math.min(worldSize, pos.X + Math.cos(angle) * r)),
            y: Math.max(0, Math.min(worldSize, pos.Y + Math.sin(angle) * r))
        }
    })

    // second pass: draw each dot averaged with its neighbors
    canvasContext.beginPath()
    for (let i = 0; i < count; i++) {
        const prev = points[(i + count - 1) % count]
        const next = points[(i + 1) % count]
        canvasContext.lineTo(
            (prev.x + points[i].x * 2 + next.x) / 4,
            (prev.y + points[i].y * 2 + next.y) / 4
        )
    }

    canvasContext.closePath() // connects the last dot to the first, or else the border has a gap
    canvasContext.fill()

    canvasContext.save()
    canvasContext.clip() // only draw inside the blob from here on
    canvasContext.lineWidth = 12
    canvasContext.stroke()
    canvasContext.restore() // turns the clip off and puts lineWidth back
}

// drawFrame uses the server's latest update to continuously draw new frames on the client between the actual server updates.
const drawFrame = () => {
    if (latestUpdate) {
        const msg = latestUpdate

        for (let i = 0; i < dots; i++) {
            const prev = jiggle[(i + dots - 1) % dots]
            const next = jiggle[(i + 1) % dots]
            jiggle[i] = jiggle[i] * 0.98 + (Math.random() - 0.5) * 2.5
            jiggle[i] = (prev + jiggle[i] * 2 + next) / 4 // average with both neighbors, so no dot sticks out alone (which creates a jagged look)
        }

        // Reset offset from previous frame's setTransform
        canvasContext.setTransform(1, 0, 0, 1, 0, 0)
        // Canvas covers entire page so top left is just (0, 0), clears the defined area
        // Clear is the one thing that shouldn't be translated, needs to cover the real screen
        canvasContext.clearRect(0, 0, mainCanvas.width, mainCanvas.height)

        const worldSize = msg.WorldSize

        const pellets = pelletsToDraw()
        // How far through the current 'glide' this frame is from 0 to 1. Time since latest update arrived / time per glide.
        const t = Math.min(1, (performance.now() - glideStart) / glideMs)

        /** @type {Record<string, Pos>} */
        const newDrawn = {}
        const playerPos = lerp(glideFrom.me, msg.PlayerPos, t)
        newDrawn.me = playerPos

        // For inner world, border and circle, translate canvas such that circle remains centered
        const midpointX = window.innerWidth / 2
        const midpointY = window.innerHeight / 2
        // world position * zoom + offset = screen position, same for Y, always centered
        const zoom = zoomFor(playerPos.R)
        const offsetX = midpointX - playerPos.X * zoom
        const offsetY = midpointY - playerPos.Y * zoom
        canvasContext.setTransform(zoom, 0, 0, zoom, offsetX, offsetY)


        canvasContext.fillStyle = "#1e1e1e"
        canvasContext.fillRect(0, 0, worldSize, worldSize)

        canvasContext.strokeStyle = "#333333"
        canvasContext.beginPath()
        for (let pos = gridSize; pos < worldSize; pos += gridSize) {
            canvasContext.moveTo(pos, 0)
            canvasContext.lineTo(pos, worldSize)
            canvasContext.moveTo(0, pos)
            canvasContext.lineTo(worldSize, pos)
        }
        canvasContext.stroke()

        // World border
        canvasContext.strokeStyle = "white"
        canvasContext.strokeRect(0, 0, worldSize, worldSize)

        pellets.forEach(pellet => {
            canvasContext.beginPath()
            canvasContext.arc(pellet.X, pellet.Y, 10 * Math.sqrt(pellet.Mass), 0, 2 * Math.PI)
            canvasContext.fillStyle = pelletColors[pellet.Id % pelletColors.length]
            canvasContext.fill()
        })

        /**@type {Pos[]} */
        const things = pellets.map(pellet => ({X: pellet.X, Y: pellet.Y, R: 10 * Math.sqrt(pellet.Mass)}))
        Object.entries(msg.AllBlobs).forEach(([id, blob]) => {
            newDrawn[id] = lerp(glideFrom[id], blob, t)
            things.push(newDrawn[id])
        })

        canvasContext.strokeStyle = "rgb(0 0 0 / 37%)"
        Object.entries(msg.AllBlobs).forEach(([id, blob]) => {
            canvasContext.fillStyle = blobColors[blob.Color]
            drawBlob(newDrawn[id], worldSize, things)
        })

        if (!msg.IsDead) {
            canvasContext.fillStyle = blobColors[myColor]
            drawBlob(playerPos, worldSize, things)
        }

        // Must use JS to style blob names because entire canvas is one HTML element.
        canvasContext.textAlign = "center"
        canvasContext.textBaseline = "middle"
        canvasContext.fillStyle = "white"
        canvasContext.strokeStyle = "black"
        canvasContext.lineWidth = 3
        canvasContext.lineJoin = "round"

        Object.entries(msg.AllBlobs).forEach(([id, blob]) => {
            const pos = newDrawn[id]

            // 0.35 is arbitrary
            let fontSize = pos.R * 0.35
            canvasContext.font = `bold ${fontSize}px sans-serif`

            const textWidth = canvasContext.measureText(blob.Name).width
            // Max width is 90% of the blob's width (R * 1.8) / (R * 2) = 0.9
            const maxWidth = pos.R * 1.8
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

window.addEventListener("mousemove", (event) => {
    mouseCoordX = event.clientX
    mouseCoordY = event.clientY
})

window.addEventListener("keydown", (event) => {
    if (event.code === "Space" && startScreen.hidden && !event.repeat) {
        event.preventDefault()
        splitPressed = true
    }
})

window.addEventListener("wheel", (event) => {
    wheelZoom = Math.min(maxWheelZoom, Math.max(1, wheelZoom - event.deltaY * 0.001))
})