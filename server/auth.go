package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// baseURL is where the site is served from, used to build Google's redirect URL.
var baseURL = baseURLFromEnv()

// baseURLFromEnv pulls the BASE_URL env var, else it defaults to localhost:8090.
func baseURLFromEnv() string {
	u := os.Getenv("BASE_URL")
	if u == "" {
		return "http://localhost:8090"
	}
	return u
}

var googleConfig = &oauth2.Config{
	ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
	ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
	RedirectURL:  baseURL + "/auth/google/callback",
	// openid alone only gives us the account ID
	Scopes:   []string{"openid"},
	Endpoint: google.Endpoint,
}

// loginHandler sends the browser to Google's sign-in page with a random state saved in a cookie
func loginHandler(w http.ResponseWriter, r *http.Request) {
	state := rand.Text()
	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/auth",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, googleConfig.AuthCodeURL(state), http.StatusFound)
}

// callbackHandler is where Google sends the browser back. It checks the state, trades the code for the account's ID, starts a session and saves the session cookie.
func callbackHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stateCookie, err := r.Cookie("oauth_state")
		if err != nil || stateCookie.Value != r.FormValue("state") {
			http.Error(w, "Sign-in expired, try again", http.StatusBadRequest)
			return
		}

		token, err := googleConfig.Exchange(r.Context(), r.FormValue("code"))
		if err != nil {
			log.Println("Error exchanging Google code: ", err)
			http.Error(w, "Sign-in failed", http.StatusBadGateway)
			return
		}

		// Token came straight from Google over HTTPS, so its userinfo answer can be trusted
		client := googleConfig.Client(r.Context(), token)
		resp, err := client.Get("https://openidconnect.googleapis.com/v1/userinfo")
		if err != nil {
			log.Println("Error getting Google user info: ", err)
			http.Error(w, "Sign-in failed", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()

		var info struct {
			Sub string `json:"sub"`
		}
		err = json.NewDecoder(resp.Body).Decode(&info)
		if err != nil || info.Sub == "" {
			log.Println("Error reading Google user info: ", err)
			http.Error(w, "Sign-in failed", http.StatusBadGateway)
			return
		}

		sessionToken := rand.Text()
		_, err = db.Exec("INSERT OR IGNORE INTO users (google_id) VALUES (?)", info.Sub)

		if err == nil {
			_, err = db.Exec("INSERT INTO sessions (token, google_id) VALUES (?, ?)", sessionToken, info.Sub)
		}

		if err != nil {
			log.Println("Error saving session: ", err)
			http.Error(w, "Sign-in failed", http.StatusInternalServerError)
			return
		}

		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    sessionToken,
			Path:     "/",
			MaxAge:   30 * 24 * 60 * 60,
			HttpOnly: true,
			Secure:   strings.HasPrefix(baseURL, "https"),
			SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

// logoutHandler deletes the session from the DB and its cookie from the browser.
func logoutHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err == nil {
			db.Exec("DELETE FROM sessions WHERE token = ?", cookie.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Path: "/", MaxAge: -1})
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

// googleIDFor returns the Google account ID of the signed in player making the request, or "" for guests.
func googleIDFor(db *sql.DB, r *http.Request) string {
	cookie, err := r.Cookie("session")
	if err != nil {
		return ""
	}

	var googleID string
	err = db.QueryRow("SELECT google_id FROM sessions WHERE token = ?", cookie.Value).Scan(&googleID)
	if err != nil {
		return ""
	}
	return googleID
}

type meResponse struct {
	SignedIn bool
	Name     string
	Best     int
}

// meHandler tells the start screen whether the player is signed in + their saved name and best score.
func meHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := meResponse{}

		googleID := googleIDFor(db, r)
		if googleID != "" {
			me.SignedIn = true
			db.QueryRow("SELECT name FROM users WHERE google_id = ?", googleID).Scan(&me.Name)
			// MAX is NULL when there are no scores yet, COALESCE turns it into 0
			db.QueryRow("SELECT COALESCE(MAX(score), 0) FROM scores WHERE google_id = ?", googleID).Scan(&me.Best)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(me)
	}
}
