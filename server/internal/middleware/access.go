package middleware

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
)

// ErrForbidden indicates that the authenticated caller is not permitted to access a carepartner.
var ErrForbidden = errors.New("forbidden")

// CarepartnerAccess reports whether the authenticated caller on ctx may access carepartnerID.
type CarepartnerAccess interface {
	AuthorizeCarepartner(ctx context.Context, carepartnerID int) error
}

// CarepartnerAuthorizer checks tablet carepartner scope directly from the request context and
// lazily queries Carepartner.caregiver_id only for caregiver sessions.
type CarepartnerAuthorizer struct {
	db *sql.DB
}

// NewCarepartnerAuthorizer creates a CarepartnerAuthorizer backed by db.
func NewCarepartnerAuthorizer(db *sql.DB) *CarepartnerAuthorizer {
	return &CarepartnerAuthorizer{db: db}
}

// AuthorizeCarepartner enforces that a tablet matches its own carepartner ID (with zero DB queries)
// and that a caregiver owns the requested carepartner. Unauthenticated contexts return ErrForbidden.
func (a *CarepartnerAuthorizer) AuthorizeCarepartner(ctx context.Context, carepartnerID int) error {
	if carepartnerID <= 0 {
		return ErrForbidden
	}
	if deviceCP, ok := DeviceCarepartnerID(ctx); ok {
		if deviceCP == carepartnerID {
			return nil
		}
		return ErrForbidden
	}
	if _, ok := UserID(ctx); ok {
		var caregiverID sql.NullInt64
		err := a.db.QueryRowContext(
			ctx,
			`SELECT caregiver_id FROM "Carepartner" WHERE id = $1`,
			carepartnerID,
		).Scan(&caregiverID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		ownerID := 0
		if caregiverID.Valid {
			ownerID = int(caregiverID.Int64)
		}
		if !AllowsCarepartner(ctx, carepartnerID, ownerID) {
			return ErrForbidden
		}
		return nil
	}
	return ErrForbidden
}

// IsAuthenticated reports whether ctx carries either a caregiver session or a device token identity.
func IsAuthenticated(ctx context.Context) bool {
	if _, ok := UserID(ctx); ok {
		return true
	}
	_, ok := DeviceCarepartnerID(ctx)
	return ok
}

func writeAccessError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "error": msg})
}

// CheckCarepartnerAccess verifies that an authenticated caregiver or tablet may access carepartnerID.
// When access is nil or the request has no auth identity yet, it allows the request to preserve
// compatibility until routes are placed behind auth middleware in PR 5.
func CheckCarepartnerAccess(w http.ResponseWriter, r *http.Request, access CarepartnerAccess, carepartnerID int) bool {
	// TODO(PR 5): reject unauthenticated requests once routes are behind auth middleware.
	if access == nil || !IsAuthenticated(r.Context()) {
		return true
	}
	err := access.AuthorizeCarepartner(r.Context(), carepartnerID)
	if errors.Is(err, ErrForbidden) {
		writeAccessError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
		return false
	}
	if err != nil {
		log.Printf("checking carepartner access failed for carepartner %d: %v", carepartnerID, err)
		writeAccessError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal Server Error")
		return false
	}
	return true
}

// CheckCaregiverCarepartnerAccess verifies that a caregiver (never a tablet) may access carepartnerID.
func CheckCaregiverCarepartnerAccess(w http.ResponseWriter, r *http.Request, access CarepartnerAccess, carepartnerID int) bool {
	if _, isDevice := DeviceCarepartnerID(r.Context()); isDevice {
		writeAccessError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
		return false
	}
	return CheckCarepartnerAccess(w, r, access, carepartnerID)
}

// CheckCaregiverSelf verifies that a device token is rejected and any authenticated caregiver
// matches caregiverID.
func CheckCaregiverSelf(w http.ResponseWriter, r *http.Request, caregiverID int) bool {
	if _, isDevice := DeviceCarepartnerID(r.Context()); isDevice {
		writeAccessError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
		return false
	}
	// TODO(PR 5): require UserID once routes are behind RequireAuth.
	if userID, ok := UserID(r.Context()); ok {
		if caregiverID <= 0 || userID != caregiverID {
			writeAccessError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
			return false
		}
	}
	return true
}
