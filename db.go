package main

import (
	"database/sql"
	"errors"
	"log"

	"github.com/go-sql-driver/mysql"
)

var db *sql.DB

func connectDB() {
	var err error
	db, err = sql.Open("mysql", "root:@tcp(127.0.0.1:3306)/db_school?charset=utf8mb4")
	if err != nil {
		log.Fatal("Connection failed: ", err)
	}
	if err = db.Ping(); err != nil {
		log.Fatal("Connection failed: ", err)
	}
}

func mysqlErrNo(err error) uint16 {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return mysqlErr.Number
	}
	return 0
}
