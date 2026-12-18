import { defineConfig, devices } from "@playwright/test"

// Its own port, so tests can run while the dev server is up on 8090
const port = 8092

export default defineConfig({
  testDir: "./tests",
  // One server for the whole run, so tests take turns on the same map
  workers: 1,
  fullyParallel: false,
  // Larger eats smaller test might exceed 30s default per test
  timeout: 60_000,
  reporter: "list",
  use: {
    baseURL: `http://localhost:${port}`,
    trace: "retain-on-failure",
  },
  projects: [
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
    { name: "firefox", use: { ...devices["Desktop Firefox"] } },
    // Safari's engine
    { name: "webkit", use: { ...devices["Desktop Safari"] } },
  ],
  // Starts the Go server before the tests and stops it after.
  // Runs from the repo root, which the server needs to find ./static
  webServer: {
    command: "go run ./server",
    url: `http://localhost:${port}`,
    env: { PORT: String(port), NO_BOTS: "1", WORLD_SIZE: "2000", DB_PATH: ":memory:"},
    reuseExistingServer: false,
    timeout: 60_000,
  },
})
