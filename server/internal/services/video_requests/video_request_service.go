package video_requests

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	model "server/internal/models/video_requests"
)

// Longest message staff can send, in characters
const MaxMessageLength = 500

var (
	ErrInvalidCarepartner  = errors.New("invalid carepartner_id")
	ErrInvalidTopic        = fmt.Errorf("topic must be one of %s", strings.Join(model.Topics, ", "))
	ErrInvalidFamilyMember = errors.New("family_member_id must be one of this carepartner's family members, and only with asking_for_someone")
	ErrInvalidMessage      = fmt.Errorf("message must be at most %d characters", MaxMessageLength)
	ErrNotFound            = errors.New("video request not found")
)

type VideoRequestService struct {
	DB *sql.DB
}

func NewVideoRequestService(db *sql.DB) *VideoRequestService {
	return &VideoRequestService{DB: db}
}

// CreateInput is a new request; FamilyMemberID and Message may be nil
type CreateInput struct {
	CarepartnerID  int
	Topic          string
	FamilyMemberID *int
	Message        *string
}

/*
AskForVideo records staff asking the caregiver for a video. The message is
trimmed and an empty one is stored as none. A family member may only be named
with asking_for_someone, and must be the carepartner's.
*/
func (s *VideoRequestService) AskForVideo(in CreateInput) (*model.VideoRequest, error) {
	if in.CarepartnerID <= 0 {
		return nil, ErrInvalidCarepartner
	}
	if !model.IsTopic(in.Topic) {
		return nil, ErrInvalidTopic
	}
	var message *string
	if in.Message != nil {
		if m := strings.TrimSpace(*in.Message); m != "" {
			if len([]rune(m)) > MaxMessageLength {
				return nil, ErrInvalidMessage
			}
			message = &m
		}
	}
	if in.FamilyMemberID != nil {
		if in.Topic != model.TopicAskingForSomeone || *in.FamilyMemberID <= 0 {
			return nil, ErrInvalidFamilyMember
		}
		belongs, err := model.FamilyMemberBelongs(s.DB, in.CarepartnerID, *in.FamilyMemberID)
		if err != nil {
			return nil, fmt.Errorf("failed to check family member: %w", err)
		}
		if !belongs {
			return nil, ErrInvalidFamilyMember
		}
	}

	created, err := model.CreateVideoRequest(s.DB, model.VideoRequest{
		CarepartnerID:  in.CarepartnerID,
		Topic:          in.Topic,
		FamilyMemberID: in.FamilyMemberID,
		Message:        message,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to save video request: %w", err)
	}
	if created == nil {
		return nil, ErrInvalidCarepartner
	}
	return created, nil
}

// ListVideoRequests lists a carepartner's requests, open ones first; with openOnly, only those
func (s *VideoRequestService) ListVideoRequests(carepartnerID int, openOnly bool) ([]model.VideoRequest, error) {
	if carepartnerID <= 0 {
		return nil, ErrInvalidCarepartner
	}
	requests, err := model.ListVideoRequests(s.DB, carepartnerID, openOnly)
	if err != nil {
		return nil, fmt.Errorf("failed to list video requests: %w", err)
	}
	return requests, nil
}

// MarkDone marks one of the carepartner's requests done; marking it again changes nothing
func (s *VideoRequestService) MarkDone(carepartnerID, id int) (*model.VideoRequest, error) {
	if carepartnerID <= 0 {
		return nil, ErrInvalidCarepartner
	}
	if id <= 0 {
		return nil, ErrNotFound
	}
	request, err := model.MarkDone(s.DB, carepartnerID, id)
	if err != nil {
		return nil, fmt.Errorf("failed to mark video request done: %w", err)
	}
	if request == nil {
		return nil, ErrNotFound
	}
	return request, nil
}
