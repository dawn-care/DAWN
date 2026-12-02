package video_requests

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	model "server/internal/models/video_requests"
	"server/internal/utils"
)

var requestColumns = []string{"id", "carepartner_id", "topic", "family_member_id", "name", "message", "created_at", "done_at"}

func newTestService(t *testing.T) (*VideoRequestService, sqlmock.Sqlmock) {
	db, mock := utils.SetupMockDB(t)
	t.Cleanup(func() { db.Close() })
	return NewVideoRequestService(db), mock
}

func ptr[T any](v T) *T { return &v }

func TestTopicsAreTheMediaSituationsPlusTwo(t *testing.T) {
	assert.Equal(t, []string{
		"wants_to_go_home", "doesnt_know_where", "anxious_or_upset", "starting_the_day", "winding_down",
		"asking_for_someone", "something_else",
	}, model.Topics)
}

func TestAskForVideo(t *testing.T) {
	svc, mock := newTestService(t)
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO "VideoRequest" (carepartner_id, topic, family_member_id, message)`)).
		WithArgs(1, "doesnt_know_where", nil, "Asked three times since lunch.").
		WillReturnRows(sqlmock.NewRows(requestColumns).
			AddRow(5, 1, "doesnt_know_where", nil, nil, "Asked three times since lunch.", time.Now(), nil))

	request, err := svc.AskForVideo(CreateInput{
		CarepartnerID: 1, Topic: "doesnt_know_where", Message: ptr("  Asked three times since lunch. "),
	})

	require.NoError(t, err)
	assert.Equal(t, 5, request.ID)
	require.NotNil(t, request.Message)
	assert.Equal(t, "Asked three times since lunch.", *request.Message)
	assert.Nil(t, request.DoneAt)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestAskForVideo_BlankMessageIsNone(t *testing.T) {
	svc, mock := newTestService(t)
	mock.ExpectQuery(`INSERT INTO "VideoRequest"`).
		WithArgs(1, "something_else", nil, nil).
		WillReturnRows(sqlmock.NewRows(requestColumns).AddRow(5, 1, "something_else", nil, nil, nil, time.Now(), nil))

	_, err := svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "something_else", Message: ptr("   ")})

	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestAskForVideo_ForAFamilyMember(t *testing.T) {
	svc, mock := newTestService(t)
	mock.ExpectQuery(regexp.QuoteMeta(`FROM "FamilyMember" WHERE id = $1 AND carepartner_id = $2`)).
		WithArgs(4, 1).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery(`INSERT INTO "VideoRequest"`).
		WithArgs(1, "asking_for_someone", 4, nil).
		WillReturnRows(sqlmock.NewRows(requestColumns).AddRow(5, 1, "asking_for_someone", 4, "Daniel", nil, time.Now(), nil))

	request, err := svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "asking_for_someone", FamilyMemberID: ptr(4)})

	require.NoError(t, err)
	require.NotNil(t, request.FamilyMemberName)
	assert.Equal(t, "Daniel", *request.FamilyMemberName)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestAskForVideo_Errors(t *testing.T) {
	svc, mock := newTestService(t)

	_, err := svc.AskForVideo(CreateInput{CarepartnerID: 0, Topic: "winding_down"})
	assert.ErrorIs(t, err, ErrInvalidCarepartner)

	_, err = svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "going_home"})
	assert.ErrorIs(t, err, ErrInvalidTopic)

	long := make([]rune, MaxMessageLength+1)
	for i := range long {
		long[i] = 'é'
	}
	_, err = svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "winding_down", Message: ptr(string(long))})
	assert.ErrorIs(t, err, ErrInvalidMessage)

	// A family member only goes with asking_for_someone
	_, err = svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "winding_down", FamilyMemberID: ptr(4)})
	assert.ErrorIs(t, err, ErrInvalidFamilyMember)

	// Another carepartner's family member
	mock.ExpectQuery(`FROM "FamilyMember"`).WithArgs(9, 1).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	_, err = svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "asking_for_someone", FamilyMemberID: ptr(9)})
	assert.ErrorIs(t, err, ErrInvalidFamilyMember)

	// No such carepartner: the INSERT ... SELECT inserts nothing
	mock.ExpectQuery(`INSERT INTO "VideoRequest"`).WithArgs(99, "winding_down", nil, nil).
		WillReturnRows(sqlmock.NewRows(requestColumns))
	_, err = svc.AskForVideo(CreateInput{CarepartnerID: 99, Topic: "winding_down"})
	assert.ErrorIs(t, err, ErrInvalidCarepartner)

	cause := errors.New("database down")
	mock.ExpectQuery(`INSERT INTO "VideoRequest"`).WillReturnError(cause)
	_, err = svc.AskForVideo(CreateInput{CarepartnerID: 1, Topic: "winding_down"})
	assert.ErrorIs(t, err, cause)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestListVideoRequests(t *testing.T) {
	svc, mock := newTestService(t)
	now := time.Now()
	mock.ExpectQuery(regexp.QuoteMeta(`ORDER BY (r.done_at IS NULL) DESC, r.created_at DESC, r.id DESC;`)).
		WithArgs(1, true).
		WillReturnRows(sqlmock.NewRows(requestColumns).
			AddRow(6, 1, "asking_for_someone", 4, "Daniel", "Keeps asking where he is.", now, nil).
			AddRow(5, 1, "wants_to_go_home", nil, nil, nil, now, nil))

	requests, err := svc.ListVideoRequests(1, true)

	require.NoError(t, err)
	require.Len(t, requests, 2)
	assert.Equal(t, "Daniel", *requests[0].FamilyMemberName)
	assert.Nil(t, requests[1].Message)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestListVideoRequests_EmptyAndErrors(t *testing.T) {
	svc, mock := newTestService(t)
	mock.ExpectQuery(`FROM "VideoRequest"`).WithArgs(2, false).WillReturnRows(sqlmock.NewRows(requestColumns))
	requests, err := svc.ListVideoRequests(2, false)
	require.NoError(t, err)
	assert.NotNil(t, requests, "none is an empty list, not nil")
	assert.Empty(t, requests)

	_, err = svc.ListVideoRequests(0, false)
	assert.ErrorIs(t, err, ErrInvalidCarepartner)

	cause := errors.New("database down")
	mock.ExpectQuery(`FROM "VideoRequest"`).WillReturnError(cause)
	_, err = svc.ListVideoRequests(1, false)
	assert.ErrorIs(t, err, cause)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestMarkDone(t *testing.T) {
	svc, mock := newTestService(t)
	now := time.Now()
	mock.ExpectQuery(regexp.QuoteMeta(`SET done_at = COALESCE(done_at, NOW())`)).
		WithArgs(5, 1).
		WillReturnRows(sqlmock.NewRows(requestColumns).AddRow(5, 1, "winding_down", nil, nil, nil, now, now))

	request, err := svc.MarkDone(1, 5)

	require.NoError(t, err)
	require.NotNil(t, request.DoneAt)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestMarkDone_Errors(t *testing.T) {
	svc, mock := newTestService(t)

	_, err := svc.MarkDone(0, 5)
	assert.ErrorIs(t, err, ErrInvalidCarepartner)
	_, err = svc.MarkDone(1, 0)
	assert.ErrorIs(t, err, ErrNotFound)

	// Another carepartner's request, or no such request
	mock.ExpectQuery(`UPDATE "VideoRequest"`).WithArgs(5, 2).WillReturnRows(sqlmock.NewRows(requestColumns))
	_, err = svc.MarkDone(2, 5)
	assert.ErrorIs(t, err, ErrNotFound)

	cause := errors.New("database down")
	mock.ExpectQuery(`UPDATE "VideoRequest"`).WillReturnError(cause)
	_, err = svc.MarkDone(1, 5)
	assert.ErrorIs(t, err, cause)
	assert.NoError(t, mock.ExpectationsWereMet())
}
