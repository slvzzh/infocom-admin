package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed index.html
var content embed.FS

var (
	primaryPool *pgxpool.Pool
	replicaPool *pgxpool.Pool
)

func main() {
	primaryAddr := os.Getenv("DB_PRIMARY")
	replicaAddr := os.Getenv("DB_REPLICA")
	if primaryAddr == "" { primaryAddr = "postgres://postgres:primarypass@pg-primary:5432/labdb" }
	if replicaAddr == "" { replicaAddr = "postgres://postgres:primarypass@pg-standby:5432/labdb" }

	var err error
	primaryPool, err = pgxpool.New(context.Background(), primaryAddr)
	if err != nil { log.Fatalf("Unable to connect to primary: %v", err) }
	if err := primaryPool.Ping(context.Background()); err != nil {
    log.Fatalf("Unable to ping primary: %v", err)
	}
	
	replicaPool, err = pgxpool.New(context.Background(), replicaAddr)
	if err != nil { log.Fatalf("Unable to connect to replica: %v", err) }
	if err := replicaPool.Ping(context.Background()); err != nil {
    log.Fatalf("Unable to ping replica: %v", err)
	}
	// Создаем таблицу (идем в primary)
	_, err = primaryPool.Exec(context.Background(), `
		CREATE TABLE IF NOT EXISTS records (
			id SERIAL PRIMARY KEY,
			created_at TIMESTAMP DEFAULT NOW(),
			val TEXT
		)
	`)
	if err != nil { log.Fatalf("Failed to init table: %v", err) }

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		data, _ := content.ReadFile("index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	})

	// Создать 1 запись (PRIMARY)
	http.HandleFunc("/api/write", func(w http.ResponseWriter, r *http.Request) {
		val := fmt.Sprintf("Запись создана в %s", time.Now().Format("15:04:05.000"))
		_, err := primaryPool.Exec(r.Context(), "INSERT INTO records (val) VALUES ($1)", val)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Write([]byte("OK"))
	})

	// Налить нагрузку (100000 записей в PRIMARY)
	http.HandleFunc("/api/load", func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 100000; i++ {
			val := fmt.Sprintf("Нагрузка #%d в %s", i, time.Now().Format("15:04:05.000"))
			primaryPool.Exec(r.Context(), "INSERT INTO records (val) VALUES ($1)", val)
		}
		w.Write([]byte("OK"))
	})

	// Прочитать записи (REPLICA)
	// Прочитать записи (REPLICA)
	http.HandleFunc("/api/read", func(w http.ResponseWriter, r *http.Request) {
		var inRecovery bool
		if err := replicaPool.QueryRow(r.Context(), "SELECT pg_is_in_recovery()").Scan(&inRecovery); err != nil {
			http.Error(w, "replica check error: "+err.Error(), http.StatusInternalServerError)
			return
		}

		rows, err := replicaPool.Query(r.Context(), "SELECT id, created_at, val FROM records ORDER BY id DESC")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type Record struct {
			ID        int       `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			Val       string    `json:"val"`
		}
		records := make([]Record, 0)
		for rows.Next() {
			var rec Record
			if err := rows.Scan(&rec.ID, &rec.CreatedAt, &rec.Val); err == nil {
				records = append(records, rec)
			}
		}

		resp := struct {
			Source     string   `json:"source"`
			InRecovery bool     `json:"in_recovery"`
			Count      int      `json:"count"`
			Records    []Record `json:"records"`
		}{
			Source:     "replica",
			InRecovery: inRecovery,
			Count:      len(records),
			Records:    records,
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(resp)
	})

	log.Println("App listening on :8082")
	http.ListenAndServe(":8082", nil)
}