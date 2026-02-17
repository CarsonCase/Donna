package db

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type DB struct {
	conn *sql.DB
}

type ModuleData struct {
	ID         int64
	ModuleName string
	Timestamp  time.Time
	Data       string
}

type Report struct {
	ID        int64
	Timestamp time.Time
	ReportMD  string
	RawDataMD string
}

type FocusResponse struct {
	ID       int64
	ReportID int64
	FocusID  int
	Response string
}

func Open(dataDir string) (*DB, error) {
	dbPath := filepath.Join(dataDir, "donna.db")
	conn, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}

	db := &DB{conn: conn}
	if err := db.migrate(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("migrating database: %w", err)
	}

	return db, nil
}

func (db *DB) Close() error {
	return db.conn.Close()
}

func (db *DB) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS module_data (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		module_name TEXT NOT NULL,
		timestamp DATETIME NOT NULL DEFAULT (datetime('now')),
		data TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS reports (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp DATETIME NOT NULL DEFAULT (datetime('now')),
		report_md TEXT NOT NULL,
		raw_data_md TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS focus_responses (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		report_id INTEGER NOT NULL,
		focus_id INTEGER NOT NULL,
		response TEXT NOT NULL,
		FOREIGN KEY (report_id) REFERENCES reports(id)
	);
	`
	_, err := db.conn.Exec(schema)
	return err
}

// InsertModuleData stores output from a push module.
func (db *DB) InsertModuleData(moduleName string, data string) error {
	_, err := db.conn.Exec(
		"INSERT INTO module_data (module_name, timestamp, data) VALUES (?, datetime('now'), ?)",
		moduleName, data,
	)
	return err
}

// GetNewModuleData returns all module data since the last report.
func (db *DB) GetNewModuleData() ([]ModuleData, error) {
	query := `
		SELECT id, module_name, timestamp, data FROM module_data
		WHERE timestamp > COALESCE(
			(SELECT MAX(timestamp) FROM reports),
			datetime('1970-01-01')
		)
		ORDER BY timestamp ASC
	`
	rows, err := db.conn.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []ModuleData
	for rows.Next() {
		var d ModuleData
		var ts string
		if err := rows.Scan(&d.ID, &d.ModuleName, &ts, &d.Data); err != nil {
			return nil, err
		}
		d.Timestamp, _ = time.Parse("2006-01-02 15:04:05", ts)
		results = append(results, d)
	}
	return results, rows.Err()
}

// InsertReport saves a completed report and its focus responses.
func (db *DB) InsertReport(reportMD string, rawDataMD string, focusResponses map[int]string) (int64, error) {
	tx, err := db.conn.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		"INSERT INTO reports (timestamp, report_md, raw_data_md) VALUES (datetime('now'), ?, ?)",
		reportMD, rawDataMD,
	)
	if err != nil {
		return 0, err
	}

	reportID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	for focusID, response := range focusResponses {
		_, err := tx.Exec(
			"INSERT INTO focus_responses (report_id, focus_id, response) VALUES (?, ?, ?)",
			reportID, focusID, response,
		)
		if err != nil {
			return 0, err
		}
	}

	return reportID, tx.Commit()
}

// GetLastNReports returns the most recent N reports.
func (db *DB) GetLastNReports(n int) ([]Report, error) {
	rows, err := db.conn.Query(
		"SELECT id, timestamp, report_md, raw_data_md FROM reports ORDER BY timestamp DESC LIMIT ?",
		n,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reports []Report
	for rows.Next() {
		var r Report
		var ts string
		if err := rows.Scan(&r.ID, &ts, &r.ReportMD, &r.RawDataMD); err != nil {
			return nil, err
		}
		r.Timestamp, _ = time.Parse("2006-01-02 15:04:05", ts)
		reports = append(reports, r)
	}
	return reports, rows.Err()
}

// GetLatestRawData returns the raw_data_md from the most recent report.
func (db *DB) GetLatestRawData() (string, error) {
	var raw string
	err := db.conn.QueryRow(
		"SELECT raw_data_md FROM reports ORDER BY timestamp DESC LIMIT 1",
	).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return raw, err
}
