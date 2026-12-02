package main

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"

	"golang.org/x/crypto/bcrypt"
)

type LoginPage struct {
	Error string
}

func authenticate(username, password string) (Session, bool, error) {
	var session Session
	var hash string
	err := db.QueryRow(
		"SELECT id, username, password, role FROM users WHERE username = ?",
		username,
	).Scan(&session.UserID, &session.Username, &hash, &session.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return Session{}, false, nil
	}
	return session, true, nil
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := currentSession(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	page := LoginPage{}
	if r.Method == http.MethodPost {
		ip := clientIP(r)
		if wait := loginLimiter.blocked(ip); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			w.WriteHeader(http.StatusTooManyRequests)
			page.Error = "Too many failed attempts. Please wait a minute and try again."
			if err := tpl.ExecuteTemplate(w, "login.html", page); err != nil {
				log.Println(err)
			}
			return
		}

		session, ok, err := authenticate(r.FormValue("username"), r.FormValue("password"))
		if err != nil {
			log.Println(err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}
		if ok {
			loginLimiter.reset(ip)
			if _, err := startSession(w, session); err != nil {
				log.Println(err)
				http.Error(w, "Server error", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		loginLimiter.fail(ip)
		page.Error = "Incorrect username or password."
	}
	if err := tpl.ExecuteTemplate(w, "login.html", page); err != nil {
		log.Println(err)
	}
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	endSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
