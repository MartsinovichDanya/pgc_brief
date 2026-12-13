package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository/postgres"
)

// MockMeetingRepository — мок репозитория встреч.
type MockMeetingRepository struct {
	mock.Mock
}

func (m *MockMeetingRepository) Create(ctx context.Context, meeting *domain.Meeting) error {
	args := m.Called(ctx, meeting)
	return args.Error(0)
}

func (m *MockMeetingRepository) GetByID(ctx context.Context, id string) (*domain.Meeting, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Meeting), args.Error(1)
}

func (m *MockMeetingRepository) GetByIDAndUserID(ctx context.Context, id, userID string) (*domain.Meeting, error) {
	args := m.Called(ctx, id, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Meeting), args.Error(1)
}

func (m *MockMeetingRepository) ListByUserID(ctx context.Context, userID string, limit, offset int) ([]domain.Meeting, int, error) {
	args := m.Called(ctx, userID, limit, offset)
	if args.Get(0) == nil {
		return nil, args.Int(1), args.Error(2)
	}
	return args.Get(0).([]domain.Meeting), args.Int(1), args.Error(2)
}

func (m *MockMeetingRepository) UpdateStatus(ctx context.Context, id, status string) error {
	args := m.Called(ctx, id, status)
	return args.Error(0)
}

func (m *MockMeetingRepository) Delete(ctx context.Context, id string) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *MockMeetingRepository) DeleteByUserID(ctx context.Context, id, userID string) error {
	args := m.Called(ctx, id, userID)
	return args.Error(0)
}

func (m *MockMeetingRepository) Search(ctx context.Context, userID, query string) ([]domain.Meeting, error) {
	args := m.Called(ctx, userID, query)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]domain.Meeting), args.Error(1)
}

func (m *MockMeetingRepository) UpdateTitle(ctx context.Context, id, userID, title string) error {
	args := m.Called(ctx, id, userID, title)
	return args.Error(0)
}

// MockTaskRepository — мок репозитория задач.
type MockTaskRepository struct {
	mock.Mock
}

func (m *MockTaskRepository) Create(ctx context.Context, task *domain.ProcessingTask) error {
	args := m.Called(ctx, task)
	return args.Error(0)
}

func (m *MockTaskRepository) GetByMeetingID(ctx context.Context, meetingID string) (*domain.ProcessingTask, error) {
	args := m.Called(ctx, meetingID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.ProcessingTask), args.Error(1)
}

func (m *MockTaskRepository) GetByID(ctx context.Context, id string) (*domain.ProcessingTask, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.ProcessingTask), args.Error(1)
}

func (m *MockTaskRepository) UpdateStatus(ctx context.Context, id string, status domain.TaskStatus, errMsg string) error {
	args := m.Called(ctx, id, status, errMsg)
	return args.Error(0)
}

func (m *MockTaskRepository) GetByStatus(ctx context.Context, status domain.TaskStatus) ([]domain.ProcessingTask, error) {
	args := m.Called(ctx, status)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]domain.ProcessingTask), args.Error(1)
}

func (m *MockTaskRepository) ClaimPending(ctx context.Context, limit int) ([]domain.ProcessingTask, error) {
	args := m.Called(ctx, limit)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]domain.ProcessingTask), args.Error(1)
}

func TestMeetingService_GetMeeting_AccessDenied(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := &postgres.MeetingTaskTx{}

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	ctx := context.Background()
	userID := "user1"
	meetingID := "meeting1"

	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(nil, domain.ErrNotFound)

	meeting, err := service.GetMeeting(ctx, userID, meetingID)

	assert.Error(t, err)
	assert.Nil(t, meeting)
	assert.ErrorIs(t, err, domain.ErrAccessDenied)
}

func TestMeetingService_GetMeeting_Success(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := &postgres.MeetingTaskTx{}

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	ctx := context.Background()
	userID := "user1"
	meetingID := "meeting1"

	expectedMeeting := &domain.Meeting{
		ID:     meetingID,
		UserID: userID,
		Status: "completed",
	}

	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(expectedMeeting, nil)

	meeting, err := service.GetMeeting(ctx, userID, meetingID)

	assert.NoError(t, err)
	assert.NotNil(t, meeting)
	assert.Equal(t, meetingID, meeting.ID)
	assert.Equal(t, userID, meeting.UserID)
}

func TestMeetingService_RenameMeeting_Success(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := &postgres.MeetingTaskTx{}

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	ctx := context.Background()
	userID := "user1"
	meetingID := "meeting1"
	newTitle := "Новое название"

	existing := &domain.Meeting{
		ID:     meetingID,
		UserID: userID,
		Title:  "Старое название",
		Status: "completed",
	}
	renamed := &domain.Meeting{
		ID:     meetingID,
		UserID: userID,
		Title:  newTitle,
		Status: "completed",
	}

	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(existing, nil).Once()
	mockMeetingRepo.On("UpdateTitle", ctx, meetingID, userID, newTitle).Return(nil).Once()
	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(renamed, nil).Once()

	meeting, err := service.RenameMeeting(ctx, userID, meetingID, "  "+newTitle+"  ")

	assert.NoError(t, err)
	assert.NotNil(t, meeting)
	assert.Equal(t, newTitle, meeting.Title)
	mockMeetingRepo.AssertExpectations(t)
}

func TestMeetingService_RenameMeeting_EmptyTitle(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := &postgres.MeetingTaskTx{}

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	ctx := context.Background()
	meeting, err := service.RenameMeeting(ctx, "user1", "meeting1", "   ")

	assert.Error(t, err)
	assert.Nil(t, meeting)
	mockMeetingRepo.AssertNotCalled(t, "UpdateTitle", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestMeetingService_RenameMeeting_AccessDenied(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := &postgres.MeetingTaskTx{}

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	ctx := context.Background()
	userID := "user1"
	meetingID := "meeting1"

	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(nil, domain.ErrNotFound).Once()

	meeting, err := service.RenameMeeting(ctx, userID, meetingID, "Новое название")

	assert.ErrorIs(t, err, domain.ErrAccessDenied)
	assert.Nil(t, meeting)
	mockMeetingRepo.AssertNotCalled(t, "UpdateTitle", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	mockMeetingRepo.AssertExpectations(t)
}
