# School App

Go student management app for Sessions 12 and 13.

## Setup

1. Import `schema.sql` into MySQL/MariaDB.
2. The database connection uses the lab's default XAMPP credentials: `root` with an empty password at `127.0.0.1:3306`.
3. From this directory, run:

   ```sh
   go mod tidy
   go run ./cmd/seedadmin
   go run .
   ```

4. Open <http://localhost:8080> and log in with `admin` / `admin123`.

The seed command creates a bcrypt password hash and can be run again safely. Set `SECURE_COOKIES=1` when serving the app over HTTPS.
