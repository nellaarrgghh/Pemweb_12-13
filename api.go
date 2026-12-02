package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
)

type StudentJSON struct {
	ID      int    `json:"id"`
	NIM     string `json:"nim"`
	Name    string `json:"name"`
	MajorID int    `json:"major_id"`
	Major   string `json:"major"`
}

type MajorJSON struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type MeJSON struct {
	ID        int    `json:"id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	CSRFToken string `json:"csrf_token"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Println(err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "Request body is too large.")
			return false
		}
		writeError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return false
	}
	return true
}

func pathID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	return id, err == nil && id > 0
}

func apiRequireLogin(next protectedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := currentSession(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "Login required.")
			return
		}
		if !csrfOK(r, session) {
			writeError(w, http.StatusForbidden, "Invalid or missing CSRF token.")
			return
		}
		next(w, r, session)
	}
}

func apiRequireAdmin(next protectedHandler) http.HandlerFunc {
	return apiRequireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
		if !s.IsAdmin() {
			writeError(w, http.StatusForbidden, "Admins only.")
			return
		}
		next(w, r, s)
	})
}

func apiLoginHandler(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if wait := loginLimiter.blocked(ip); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "Too many failed attempts. Try again later.")
		return
	}

	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	session, ok, err := authenticate(input.Username, input.Password)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	if !ok {
		loginLimiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "Incorrect username or password.")
		return
	}
	loginLimiter.reset(ip)
	session, err = startSession(w, session)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	writeJSON(w, http.StatusOK, meOf(session))
}

func meOf(s Session) MeJSON {
	return MeJSON{ID: s.UserID, Username: s.Username, Role: s.Role, CSRFToken: s.CSRF}
}

func apiMeHandler(w http.ResponseWriter, r *http.Request, s Session) {
	writeJSON(w, http.StatusOK, meOf(s))
}

func apiLogoutHandler(w http.ResponseWriter, r *http.Request, s Session) {
	endSession(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func getStudent(id int) (StudentJSON, error) {
	var student StudentJSON
	err := db.QueryRow(`
		SELECT s.id, s.nim, s.name, s.major_id, m.name
		FROM students s
		JOIN majors m ON s.major_id = m.id
		WHERE s.id = ?`, id,
	).Scan(&student.ID, &student.NIM, &student.Name, &student.MajorID, &student.Major)
	return student, err
}

func apiListStudents(w http.ResponseWriter, r *http.Request, s Session) {
	rows, err := db.Query(`
		SELECT s.id, s.nim, s.name, s.major_id, m.name
		FROM students s
		JOIN majors m ON s.major_id = m.id
		ORDER BY s.id DESC`)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	defer rows.Close()

	students := []StudentJSON{}
	for rows.Next() {
		var student StudentJSON
		if err := rows.Scan(&student.ID, &student.NIM, &student.Name, &student.MajorID, &student.Major); err != nil {
			log.Println(err)
			writeError(w, http.StatusInternalServerError, "Server error.")
			return
		}
		students = append(students, student)
	}
	if err := rows.Err(); err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	writeJSON(w, http.StatusOK, students)
}

func apiGetStudent(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The id must be a positive number.")
		return
	}
	student, err := getStudent(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Student not found.")
		return
	}
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	writeJSON(w, http.StatusOK, student)
}

func apiListMajors(w http.ResponseWriter, r *http.Request, s Session) {
	majors, err := listMajors()
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	result := make([]MajorJSON, 0, len(majors))
	for _, major := range majors {
		result = append(result, MajorJSON{ID: major.ID, Name: major.Name})
	}
	writeJSON(w, http.StatusOK, result)
}

func validateInput(input StudentJSON) string {
	return validateStudent(StudentForm{NIM: input.NIM, Name: input.Name, MajorID: input.MajorID})
}

func apiCreateStudent(w http.ResponseWriter, r *http.Request, s Session) {
	var input StudentJSON
	if !readJSON(w, r, &input) {
		return
	}
	if message := validateInput(input); message != "" {
		writeError(w, http.StatusUnprocessableEntity, message)
		return
	}
	result, err := db.Exec(
		"INSERT INTO students (nim, name, major_id) VALUES (?, ?, ?)",
		input.NIM, input.Name, input.MajorID,
	)
	if err != nil {
		status := http.StatusInternalServerError
		if mysqlErrNo(err) == 1452 {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, saveError(err))
		return
	}
	id, err := result.LastInsertId()
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	created, err := getStudent(int(id))
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	w.Header().Set("Location", "/api/students/"+strconv.FormatInt(id, 10))
	writeJSON(w, http.StatusCreated, created)
}

func apiUpdateStudent(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The id must be a positive number.")
		return
	}
	if _, err := getStudent(id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Student not found.")
		return
	} else if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	var input StudentJSON
	if !readJSON(w, r, &input) {
		return
	}
	if message := validateInput(input); message != "" {
		writeError(w, http.StatusUnprocessableEntity, message)
		return
	}
	if _, err := db.Exec(
		"UPDATE students SET nim = ?, name = ?, major_id = ? WHERE id = ?",
		input.NIM, input.Name, input.MajorID, id,
	); err != nil {
		status := http.StatusInternalServerError
		if mysqlErrNo(err) == 1452 {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, saveError(err))
		return
	}
	updated, err := getStudent(id)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func apiDeleteStudent(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The id must be a positive number.")
		return
	}
	result, err := db.Exec("DELETE FROM students WHERE id = ?", id)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	affected, err := result.RowsAffected()
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "Student not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type APIPage struct {
	User Session
}

func apiDemoHandler(w http.ResponseWriter, r *http.Request, s Session) {
	if err := tpl.ExecuteTemplate(w, "api.html", APIPage{User: s}); err != nil {
		log.Println(err)
	}
}
