package main

import (
	"time"
)

type pellet struct {
	Id,
	X,
	Y,
	Mass int
}

type piece struct {
	id       int64
	position posUpdate
	mass     float64
	launchX,
	launchY float64
	mergeAt time.Time
}

type player struct {
	name         string
	cursorTarget posUpdate
	pieces       []piece
	isDead       bool
	isBot        bool
	wanderUntil  time.Time
	score        float64
	googleID     string // "" for guests and bots
	color        int
}

type posUpdate struct {
	X,
	Y,
	R int
}

type ClientUpdate struct {
	Pellets          map[int]pellet
	PlayerPos        posUpdate
	AllBlobs         map[int64]blobUpdate
	IsDead           bool
	RoundSecondsLeft int
	Leaderboard      []LeaderboardEntry
	WorldSize        int
	Score            int
}

type clientInput struct {
	X,
	Y int
	Split bool
}

type ClientMsg struct {
	id          int64
	isJoining   bool
	isLeaving   bool
	updateChan  chan ClientUpdate
	cursorPos   posUpdate
	name        string
	googleID    string
	color       int
	isSplitting bool
}

type LeaderboardEntry struct {
	Name string
	Mass int
}

type blobUpdate struct {
	X,
	Y,
	R int
	Name  string
	Color int
}
