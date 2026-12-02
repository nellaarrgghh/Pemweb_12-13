package main

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
)

type StudentRow struct {
	ID        int
	NIM       string
	Name      string
	MajorName string
}

type Major struct {
	ID   int
	Name string
}

type StudentForm struct {
	ID      int
	NIM     string
	Name    string
	MajorID int
}

type IndexPage struct {
	User     Session
	Students []StudentRow
}

type FormPage struct {
	User    Session
	Student StudentForm
	Majors  []Major
	Error   string
}

func indexHandler(w http.ResponseWriter, r *http.Request, s Session) {
	rows, err := db.Query(`
		SELECT s.id, s.nim, s.name, m.name AS major_name
		FROM students s
		JOIN majors m ON s.major_id = m.id
		ORDER BY s.id DESC`)
	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	page := IndexPage{User: s}
	for rows.Next() {
		var student StudentRow
		if err := rows.Scan(&student.ID, &student.NIM, &student.Name, &student.MajorName); err != nil {
			log.Println(err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}
		page.Students = append(page.Students, student)
	}
	if err := rows.Err(); err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	if err := tpl.ExecuteTemplate(w, "index.html", page); err != nil {
		log.Println(err)
	}
}

func listMajors() ([]Major, error) {
	rows, err := db.Query("SELECT id, name FROM majors ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var majors []Major
	for rows.Next() {
		var major Major
		if err := rows.Scan(&major.ID, &major.Name); err != nil {
			return nil, err
		}
		majors = append(majors, major)
	}
	return majors, rows.Err()
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func studentFromForm(r *http.Request) StudentForm {
	majorID, _ := strconv.Atoi(r.FormValue("major_id"))
	return StudentForm{
		NIM:     strings.TrimSpace(r.FormValue("nim")),
		Name:    strings.TrimSpace(r.FormValue("name")),
		MajorID: majorID,
	}
}

func validateStudent(student StudentForm) string {
	switch {
	case !isDigits(student.NIM):
		return "NIM must be a valid number!"
	case student.Name == "":
		return "Name is required."
	case student.MajorID <= 0:
		return "Please choose a major."
	default:
		return ""
	}
}

func saveError(err error) string {
	if mysqlErrNo(err) == 1452 {
		return "That major does not exist."
	}
	log.Println(err)
	return "Could not save the student."
}

func createHandler(w http.ResponseWriter, r *http.Request, s Session) {
	majors, err := listMajors()
	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	page := FormPage{User: s, Majors: majors}

	if r.Method == http.MethodPost {
		page.Student = studentFromForm(r)
		page.Error = validateStudent(page.Student)
		if page.Error == "" {
			_, err := db.Exec(
				"INSERT INTO students (nim, name, major_id) VALUES (?, ?, ?)",
				page.Student.NIM, page.Student.Name, page.Student.MajorID,
			)
			if err == nil {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			page.Error = saveError(err)
		}
	}
	if err := tpl.ExecuteTemplate(w, "create.html", page); err != nil {
		log.Println(err)
	}
}

func editHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil || id <= 0 {
		http.Error(w, "Invalid student id.", http.StatusBadRequest)
		return
	}

	var current StudentForm
	err = db.QueryRow(
		"SELECT id, nim, name, major_id FROM students WHERE id = ?", id,
	).Scan(&current.ID, &current.NIM, &current.Name, &current.MajorID)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Student not found.", http.StatusNotFound)
		return
	}
	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	majors, err := listMajors()
	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	page := FormPage{User: s, Student: current, Majors: majors}

	if r.Method == http.MethodPost {
		page.Student = studentFromForm(r)
		page.Student.ID = id
		page.Error = validateStudent(page.Student)
		if page.Error == "" {
			_, err := db.Exec(
				"UPDATE students SET nim = ?, name = ?, major_id = ? WHERE id = ?",
				page.Student.NIM, page.Student.Name, page.Student.MajorID, id,
			)
			if err == nil {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			page.Error = saveError(err)
		}
	}
	if err := tpl.ExecuteTemplate(w, "edit.html", page); err != nil {
		log.Println(err)
	}
}

func deleteHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, err := strconv.Atoi(r.PostFormValue("id"))
	if err != nil || id <= 0 {
		http.Error(w, "Invalid student id.", http.StatusBadRequest)
		return
	}
	if _, err := db.Exec("DELETE FROM students WHERE id = ?", id); err != nil {
		log.Println(err)
		http.Error(w, "Could not delete the student.", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
