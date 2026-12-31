package main

import (
	"cmp"
	"math/rand"
	"slices"
	"strconv"
	"strings"
)

var adjectives = []string{"funny", "silly", "ugly", "pretty", "nasty", "prosperous", "talented", "cynical", "rude", "beautiful", "defiant", "handsome", "rich", "super", "tasty"}
var nouns = []string{"gopher", "fox", "rabbit", "wolf", "lion", "goose", "raccoon", "walrus", "guy", "clown", "joker", "wizard", "potato", "pickle"}

// randomName builds a random name by combining a random adjective with a random noun.
func randomName() string {
	selectedAdjective := adjectives[rand.Intn(len(adjectives))]
	selectedNoun := nouns[rand.Intn(len(nouns))]

	return selectedAdjective + " " + selectedNoun
}

// cleanName trims and caps the length of a custom name, or provides a random name if nothing is set.
func cleanName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return randomName()
	}

	// Use runes to avoid chopping special chars in half
	runes := []rune(name)
	if len(runes) > maxNameLength {
		return string(runes[:maxNameLength])
	}

	return name
}

// cleanColor converts a player's chosen color to a number or returns 0 if missing/invalid.
func cleanColor(raw string) int {
	color, err := strconv.Atoi(raw)
	if err != nil || color < 0 || color >= blobColorCount {
		return 0
	}
	return color
}

// buildLeaderBoard builds the list of LeaderboardEntry for rendering on the client.
// The leaderboard contains the top leaderBoardSize living players with the highest mass first.
func buildLeaderBoard(playerMap map[int64]player) []LeaderboardEntry {
	ids := []int64{}

	for playerId, thisPlayer := range playerMap {
		if !thisPlayer.isDead {
			ids = append(ids, playerId)
		}
	}

	slices.SortFunc(ids, func(a, b int64) int {
		playerA := playerMap[a]
		playerB := playerMap[b]

		// Sorting by mass (highest mass goes first)
		massA := totalMass(playerA)
		massB := totalMass(playerB)
		if massA != massB {
			return cmp.Compare(massB, massA)
		}

		// If the masses are the same, we just compare their ids to avoid reshuffling.
		return cmp.Compare(a, b)
	})

	entries := []LeaderboardEntry{}
	for i := range min(len(ids), leaderBoardSize) {
		thisId := ids[i]
		thisPlayer := playerMap[thisId]
		entries = append(entries, LeaderboardEntry{
			Name: thisPlayer.name,
			Mass: int(totalMass(thisPlayer)),
		})
	}

	return entries
}
