package video_requests

import (
	"database/sql"
	"slices"
	"time"

	"server/internal/db"
	"server/internal/models/media"
)

// Topics staff can ask for a video about, beyond the media situations
const (
	TopicAskingForSomeone = "asking_for_someone"
	TopicSomethingElse    = "something_else"
)

/*
Topics are the media situations staff browse by (media.Situations), so a request
lines up with how the new video will be tagged, plus asking for someone (media is
tagged with the family member instead) and something else. Staff app wording is in
staff/data/mock.ts (SITUATIONS) and the request screen; caregiver wording is in
caregiver/src/requests/constants.ts.
*/
var Topics = append(slices.Clone(media.Situations), TopicAskingForSomeone, TopicSomethingElse)

// IsTopic reports whether t is one of Topics
func IsTopic(t string) bool {
	return slices.Contains(Topics, t)
}

/*
VideoRequest is staff asking a carepartner's caregiver for a video.
FamilyMemberID, FamilyMemberName - who they are asking for, with asking_for_someone; nil if not named
(or since deleted)
Message - what staff typed; nil if nothing
DoneAt - when the caregiver marked it done; nil while it is open
*/
type VideoRequest struct {
	ID               int        `json:"id"`
	CarepartnerID    int        `json:"carepartner_id"`
	Topic            string     `json:"topic"`
	FamilyMemberID   *int       `json:"family_member_id"`
	FamilyMemberName *string    `json:"family_member_name"`
	Message          *string    `json:"message"`
	CreatedAt        time.Time  `json:"created_at"`
	DoneAt           *time.Time `json:"done_at"`
}

// selectRequests reads a request with its family member's name, from "r" (a VideoRequest row)
const selectRequests = `
	SELECT r.id, r.carepartner_id, r.topic, r.family_member_id, f.name, r.message, r.created_at, r.done_at
	FROM r LEFT JOIN "FamilyMember" f ON f.id = r.family_member_id
`

func scanVideoRequest(row db.Scanner) (*VideoRequest, error) {
	v := &VideoRequest{}
	if err := row.Scan(&v.ID, &v.CarepartnerID, &v.Topic, &v.FamilyMemberID, &v.FamilyMemberName, &v.Message, &v.CreatedAt, &v.DoneAt); err != nil {
		return nil, err
	}
	return v, nil
}

// FamilyMemberBelongs reports whether the family member is the carepartner's
func FamilyMemberBelongs(q db.QueryRower, carepartnerID, familyMemberID int) (bool, error) {
	var belongs bool
	err := q.QueryRow(`SELECT EXISTS (SELECT 1 FROM "FamilyMember" WHERE id = $1 AND carepartner_id = $2);`,
		familyMemberID, carepartnerID).Scan(&belongs)
	return belongs, err
}

// CreateVideoRequest saves a request; returns nil if the carepartner doesn't exist
func CreateVideoRequest(q db.QueryRower, v VideoRequest) (*VideoRequest, error) {
	created, err := scanVideoRequest(q.QueryRow(`
		WITH r AS (
			INSERT INTO "VideoRequest" (carepartner_id, topic, family_member_id, message)
			SELECT c.id, $2, $3, $4 FROM "Carepartner" c WHERE c.id = $1
			RETURNING *
		)`+selectRequests+`;`,
		v.CarepartnerID, v.Topic, v.FamilyMemberID, v.Message))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return created, err
}

// ListVideoRequests lists a carepartner's requests: open ones first, newest first.
// With openOnly, only open ones.
func ListVideoRequests(q db.Querier, carepartnerID int, openOnly bool) ([]VideoRequest, error) {
	rows, err := q.Query(`
		WITH r AS (
			SELECT * FROM "VideoRequest" WHERE carepartner_id = $1 AND (NOT $2 OR done_at IS NULL)
		)`+selectRequests+`
		ORDER BY (r.done_at IS NULL) DESC, r.created_at DESC, r.id DESC;
	`, carepartnerID, openOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	requests := []VideoRequest{}
	for rows.Next() {
		v, err := scanVideoRequest(rows)
		if err != nil {
			return nil, err
		}
		requests = append(requests, *v)
	}
	return requests, rows.Err()
}

// MarkDone marks a carepartner's request done (keeping the first time if it already was).
// Returns nil if the carepartner has no request with that ID.
func MarkDone(q db.QueryRower, carepartnerID, id int) (*VideoRequest, error) {
	v, err := scanVideoRequest(q.QueryRow(`
		WITH r AS (
			UPDATE "VideoRequest" SET done_at = COALESCE(done_at, NOW())
			WHERE id = $1 AND carepartner_id = $2
			RETURNING *
		)`+selectRequests+`;`, id, carepartnerID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return v, err
}
