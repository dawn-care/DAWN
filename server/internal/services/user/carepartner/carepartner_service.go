package carepartner

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"server/internal/models/screen_settings"
	"server/internal/models/user/carepartner"
)

// ObjectRemover removes stored media objects after a carepartner is deleted.
type ObjectRemover interface {
	Remove(ctx context.Context, key string) error
}

type CarepartnerService struct {
	DB         *sql.DB
	MediaStore ObjectRemover
}

func NewCarepartnerService(db *sql.DB) *CarepartnerService {
	return &CarepartnerService{DB: db}
}

func (s *CarepartnerService) WithMediaStore(store ObjectRemover) *CarepartnerService {
	s.MediaStore = store
	return s
}

// ─────────────────────────────────────────────
// CREATE
// ─────────────────────────────────────────────

// CreateCarepartner creates the carepartner and their default screen settings together
func (s *CarepartnerService) CreateCarepartner(c *carepartner.Carepartner) error {
	if c == nil {
		return errors.New("carepartner is nil")
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := carepartner.CreateCarepartner(tx, c); err != nil {
		return err
	}
	if err := screen_settings.CreateDefaultScreenSettings(tx, c.ID); err != nil {
		return err
	}

	return tx.Commit()
}

// ─────────────────────────────────────────────
// READ
// ─────────────────────────────────────────────

func (s *CarepartnerService) GetCarepartnerByID(id int) (*carepartner.Carepartner, error) {
	if id <= 0 {
		return nil, errors.New("invalid carepartner ID")
	}
	return carepartner.GetCarepartnerByID(s.DB, id)
}

func (s *CarepartnerService) GetAllCarepartners() ([]carepartner.Carepartner, error) {
	return carepartner.GetAllCarepartners(s.DB)
}

// ─────────────────────────────────────────────
// UPDATE
// ─────────────────────────────────────────────

func (s *CarepartnerService) UpdateCarepartner(c *carepartner.Carepartner) error {
	if c.ID <= 0 {
		return errors.New("invalid carepartner ID")
	}
	return carepartner.UpdateCarepartner(s.DB, c)
}

// ─────────────────────────────────────────────
// DELETE
// ─────────────────────────────────────────────

func (s *CarepartnerService) DeleteCarepartner(id int) error {
	if id <= 0 {
		return errors.New("invalid carepartner ID")
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var objectKeys []string
	if s.MediaStore != nil {
		rows, err := tx.Query(`SELECT object_key FROM "Media" WHERE carepartner_id = $1`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				rows.Close()
				return err
			}
			objectKeys = append(objectKeys, key)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}

	// DevicePairing and Playback reference Carepartner without ON DELETE CASCADE.
	if _, err := tx.Exec(`DELETE FROM "DevicePairing" WHERE carepartner_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM "Playback" WHERE carepartner_id = $1`, id); err != nil {
		return err
	}
	if err := carepartner.DeleteCarepartner(tx, id); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	// Remove MinIO media blobs only after commit; log failures rather than
	// reporting an error since the database records are already deleted.
	if s.MediaStore != nil && len(objectKeys) > 0 {
		for _, key := range objectKeys {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := s.MediaStore.Remove(ctx, key)
			cancel()
			if err != nil {
				log.Printf("carepartner: deleted carepartner %d but failed to remove media object %s: %v", id, key, err)
			}
		}
	}

	return nil
}
