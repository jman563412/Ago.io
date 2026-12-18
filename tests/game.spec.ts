import { expect, Page, test } from "@playwright/test"

// Same types from Go server
type PosUpdate = {
    X: number,
    Y: number,
    R: number,
}
type Pellet = {
    Id: number,
    X: number,
    Y: number,
}
type ClientUpdate = {
    Pellets: Record<string, Pellet>,
    PlayerPos: PosUpdate,
    AllBlobs: Record<string, PosUpdate>, // JSON object keys are always strings
    IsDead: boolean,
    Leaderboard: { Name: string, Mass: number }[],
    Score: number,
}
type Pos = {
    X: number,
    Y: number,
}

// Helper to fetch the latest server update (sent by server and saved by client), all positions are world coords
async function getLastUpdate(page: Page): Promise<ClientUpdate> {
    return await page.evaluate(() => (window as any).lastUpdate)
}

// Fetches PlayerPos from window.lastUpdate
async function getLastPlayerPos(page: Page) {
    return (await getLastUpdate(page)).PlayerPos
}

// Returns the pellet nearest to the player blob
async function getNearestPellet(page: Page, update: ClientUpdate) {
    const playerPos = update.PlayerPos
    const pellets = Object.values(update.Pellets)

    // Find the nearest pellet to blob
    let target = pellets[0]
    let targetDist = Infinity
    for (const pellet of pellets) {
        const dist = Math.hypot(pellet.X - playerPos.X, pellet.Y - playerPos.Y)
        if (dist < targetDist) {
            target = pellet
            targetDist = dist
        }
    }

    return target
}

// Moves the mouse in the direction of the line going through the target
async function aimAt(page: Page, playerPos: Pos, target: Pos) {
    // Calculate distance to target pellet and move mouse 300px toward it
    // dx/dist and dy/dist are the direction to the pellet, dividing by dist gives the x and y parts of the unit vector
    // * 300 puts mouse 300 px from the blob (which is at (640, 360)) in the direction of the line going THROUGH the pellet
    const dx = target.X - playerPos.X
    const dy = target.Y - playerPos.Y
    const dist = Math.hypot(dx, dy)

    // Avoid 0 division
    if (dist === 0) {
        return
    }

    await page.mouse.move(640 + 300 * dx / dist, 360 + 300 * dy / dist)
}

// Continue steering the player blob to the target pellet until it no longer exists in the latest server update
async function waitUntilPelletEaten(page: Page, target: Pellet) {
    await expect(async() => {
        const update = await getLastUpdate(page)

        // As long as the target pellet still exists, keep steering towards it
        if (update.Pellets[target.Id]) {
            await aimAt(page, update.PlayerPos, target)
        }

        expect(update.Pellets[target.Id]).toBeUndefined()
    }).toPass({timeout: 10_000, intervals: [100]})
}

// Continue steering eater blob to prey blob until IsDead from prey blob's updates is set true
async function waitUntilPreyEaten(eaterPage: Page, preyPage: Page) {
    // Prey can spawn on pellets and tie with or outgrow eater, just make eater eat more pellets until it's larger than the prey blob
    while ((await getLastPlayerPos(eaterPage)).R <= (await getLastPlayerPos(preyPage)).R) {
        const update = await getLastUpdate(eaterPage)
        const nearestPellet = await getNearestPellet(eaterPage, update)
        await waitUntilPelletEaten(eaterPage, nearestPellet)
    }

    await expect(async() => {
        const eaterLastUpdate = await getLastUpdate(eaterPage)
        const preyLastUpdate = await getLastUpdate(preyPage)

        if (!preyLastUpdate.IsDead) {
            await aimAt(eaterPage, eaterLastUpdate.PlayerPos, preyLastUpdate.PlayerPos)
        }

        expect(preyLastUpdate.IsDead).toBe(true)
    }).toPass({timeout: 15_000, intervals: [100]}) // worst case time is opposite corners, 2830px / 375px per second = ~7.5 seconds
}

// Helper to join game plus handle chromium mousemove on page load
async function joinGame(page: Page) {
    // baseURL in playwright config autofills host and port
    await page.goto("/")

    await page.locator("#play").click()

    // Wait for first playerpos update from server
    await page.waitForFunction(() => (window as any).lastUpdate)

    // Chromium has a weird behavior where it emits a mousemove event at (0, 0) on page load, which steers the blob up-left for a tick
    // Recenter the mouse and let a few ticks pass so we know blob is still
    await page.mouse.move(640, 360)
    await page.waitForTimeout(100)
}

test("blob moves toward cursor", async({page}) => {
    await joinGame(page)

    // Read start position
    const startPos = await getLastPlayerPos(page)
    // Steer towards the side with more room (1000 is worldSize midpoint)
    const direction = startPos.X < 1000 ? 1: -1

    // Initial viewport center is at (640, 360)
    await page.mouse.move(640 + 300 * direction, 360)
    await page.waitForTimeout(1000)

    // Read end position
    const endPos = await getLastPlayerPos(page)

    // Every 33ms tick we move 12.5 pixels at startin size (const stepSize = 12.5), ~375px/s
    // measured 348-390 pixels locally
    expect((endPos.X - startPos.X) * direction).toBeGreaterThanOrEqual(325)
    // Mouse is level with the blob (screen Y 360), so yDist is 0 and Y never changes
    expect(endPos.Y).toBe(startPos.Y)
})

test("blob stops at map edge", async({page}) => {
    await joinGame(page)

    const startPos = await getLastPlayerPos(page)

    await page.mouse.move(940, 360)

    // The trip from spawn coords [0, 2000] to map border (x = 2000) is ~375 px/s so ~5.3 seconds worst case
    await expect.poll(
        () => getLastUpdate(page).then(update => update.PlayerPos.X),
        {timeout: 10000},
    ).toBe(2000)

    // Wait some more after hitting edge of the map, pos.X should stay the same and not go outside map
    await page.waitForTimeout(500)

    const endPos = await getLastPlayerPos(page)

    // X should still be at 2000, Y never changes
    expect(endPos.X).toBe(2000)
    expect(endPos.Y).toBe(startPos.Y)
})

test("eating pellet removes it and grows blob", async({page}) => {
    await joinGame(page)

    const update = await getLastUpdate(page)
    const playerPos = update.PlayerPos

    const target = await getNearestPellet(page, update)

    // Wait until target pellet's ID is gone (was eaten)
    await waitUntilPelletEaten(page, target)

    // R should be larger after eating the pellet
    const endPos = await getLastPlayerPos(page)
    expect(endPos.R).toBeGreaterThan(playerPos.R)
})

test("eaten pellet gets replaced", async({page}) => {
    await joinGame(page)

    const update = await getLastUpdate(page)
    const startIds = Object.keys(update.Pellets)

    const target = await getNearestPellet(page, update)

    // Wait until target pellet's ID is gone like in grows blob test
    await waitUntilPelletEaten(page, target)

    const end = await getLastUpdate(page)
    const endIds = Object.keys(end.Pellets)

    // pellet map should still be length 50
    expect(endIds.length).toBe(50)
    // new pellet map should no longer contain the original target pellet's ID
    expect(endIds).not.toContain(String(target.Id))
    // new pellet map has a pellet with ID that DNE in the original
    expect(endIds.some(id => !startIds.includes(id))).toBe(true)
})

// Runs before the tests where a blob gets eaten. Those save scores of ~26+, which would take this test much longer to beat with pellets.
test("finished life shows up in all time top 5", async({page, browserName}) => {
    // All browsers share one database, so each needs its own name
    const name = `top ${browserName}`
    await page.goto("/")
    await page.locator("#nameInput").fill(name)
    await page.locator("#play").click()
    await page.waitForFunction(() => (window as any).lastUpdate)

    // Other tests save scores too, so keep eating pellets until this one beats 5th place
    const saved = await (await page.request.get("/top-scores")).json()
    const scoreToBeat = saved.length < 5 ? 0 : saved[4].Score
    while ((await getLastUpdate(page)).Score <= scoreToBeat) {
        const update = await getLastUpdate(page)
        await waitUntilPelletEaten(page, await getNearestPellet(page, update))
    }

    // Leaving ends the life so score should be there after a reload
    await expect(async() => {
        await page.reload()
        await expect(page.locator("#topScores")).toContainText(name, { timeout: 500 })
    }).toPass({ timeout: 5_000})
})

test("bigger blob eats smaller blob", async({page}) => {
    const eater = page
    await joinGame(eater)

    // Eater finds and eats nearest pellet to gain some size
    const lastUpdate = await getLastUpdate(eater)
    const nearestPellet = await getNearestPellet(eater, lastUpdate)
    await waitUntilPelletEaten(eater, nearestPellet)

    // Move eater mouse to screen center, keep blob still
    await eater.mouse.move(640, 360)
    const eaterBefore = await getLastPlayerPos(eater)

    // page from the same browser context picks up baseURL and the viewport from playwright.config.ts
    const prey = await eater.context().newPage()
    // Prey spawns at a random point and remains still bc mouse is centered
    await joinGame(prey)

    // Larger blob eats smaller
    await waitUntilPreyEaten(eater, prey)

    const final = await getLastUpdate(eater)
    // Eater's lastUpdate.AllBlobs should no longer include the prey blob
    expect(Object.keys(final.AllBlobs).length).toBe(1)

    // R = 10 * sqrt(mass) from radiusFor in blobs.go.
    // The masses are combined, radiusFor solved for mass is the blob's R^2 / 100
    const eaterMass = eaterBefore.R ** 2 / 100
    const preyMass = 50 ** 2 / 100
    const expectedR = 10 * Math.sqrt(eaterMass + preyMass)
    // Math.floor bc the server's radiusFor() rounds R, while tests have to work out mass from the rounded R, so derived mass here can be > true mass on the server -> expected R might be higher than the true R
    // >= because the eater might eat pellets along the way
    expect(final.PlayerPos.R).toBeGreaterThanOrEqual(Math.floor(expectedR))

    // At least 1 pellet + the prey's starting mass (25)
    expect(final.Score).toBeGreaterThanOrEqual(26)
})

test("start screen works", async({page}) => {
    const eater = page
    await joinGame(eater)

    // Eater finds and eats nearest pellet to gain some size
    const lastUpdate = await getLastUpdate(eater)
    const nearestPellet = await getNearestPellet(eater, lastUpdate)
    await waitUntilPelletEaten(eater, nearestPellet)

    // Move eater mouse to screen center, keep blob still
    await eater.mouse.move(640, 360)

    // page from the same browser context picks up baseURL and the viewport from playwright.config.ts
    const prey = await eater.context().newPage()
    // Prey spawns at a random point and remains still bc mouse is centered
    await joinGame(prey)

    // Larger blob eats smaller
    await waitUntilPreyEaten(eater, prey)

    // Start screen should be visible once prey is dead
    const startScreen = prey.locator("#startScreen")
    await expect(startScreen).toBeVisible()

    // Score should be present on start screen
    await expect(prey.locator("#lastScore")).toContainText("Score: ")

    // There's a tiny chance prey can respawn directly under eater if we don't kill it
    await eater.close()

    await prey.locator("#play").click()

    // Wait for the prey to rejoin
    await expect(async () => {
        const update = await getLastUpdate(prey)
        expect(update.IsDead).toBe(false)

        // Blob respawn can land on a pellet and eat it in the first tick, allow a few over 50
        expect(update.PlayerPos.R).toBeGreaterThanOrEqual(50)
        expect(update.PlayerPos.R).toBeLessThan(55)
    }).toPass({ timeout: 5_000 })

    // Start screen should no longer be visible
    await expect(startScreen).toBeHidden()

    // Get single pixel below center of blob (avoiding name text) to check color of respawned blob
    // We know if it's red that it's prey's actual blob and it respawned
    // Keep retrying until it's red (webkit sometimes reads the blob before it renders)
    await expect(async () => {
        const blobPixel = await prey.evaluate(() => {
            const data = document.querySelector("canvas")!.getContext("2d")!.getImageData(640, 395, 1, 1).data
            return Array.from(data)
        })
        expect(blobPixel).toEqual([255, 0, 0, 255])
    }).toPass({ timeout: 5_000})
})

test("leaderboard ranks by highest mass", async({page}) => {
    // Same initial setup as bigger eats smaller test
    const eater = page
    await joinGame(eater)

    const lastUpdate = await getLastUpdate(eater)
    const nearestPellet = await getNearestPellet(eater, lastUpdate)
    await waitUntilPelletEaten(eater, nearestPellet)

    await eater.mouse.move(640, 360)

    // A second player joins, leaderboard should update.
    const second = await page.context().newPage()
    await joinGame(second)

    // 2 players so leaderboard should have 2 entries
    await expect(page.locator("#leaderboard li")).toHaveCount(2)
    const board = (await getLastUpdate(page)).Leaderboard
    // Mass values on leaderboard should update correctly
    expect(board[0].Mass).toBeGreaterThan(25)
    // First leaderboard row should never have a mass lower than subsequent rows
    expect(board[0].Mass).toBeGreaterThanOrEqual(board[1].Mass)
})

test("chosen name is saved and reloaded", async({page}) => {
    await page.goto("/")
    await page.locator("#nameInput").fill("gopher king")
    await page.locator("#play").click()

    // Server sends the name back on the leaderboard
    await expect(page.locator("#leaderboard")).toContainText("gopher king")

    // Name is still filled in after a reload
    await page.reload()
    await expect(page.locator("#nameInput")).toHaveValue("gopher king")
})

test("sign in link goes to Google", async({page}) => {
    // Real sign-in needs a Google account, only check the first hop
    const response = await page.request.get("/auth/google/login", {maxRedirects: 0})
    expect(response.status()).toBe(302)
    expect(response.headers()["location"]).toContain("accounts.google.com")

    await page.goto("/")
    await expect(page.locator("#signIn")).toBeVisible()
    await expect(page.locator("#account")).toBeHidden()
})