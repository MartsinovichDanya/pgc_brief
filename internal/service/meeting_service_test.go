package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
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

// MockMeetingTaskTxRepository — мок транзакционного репозитория.
type MockMeetingTaskTxRepository struct {
	mock.Mock
}

func (m *MockMeetingTaskTxRepository) CreateMeetingWithTask(ctx context.Context, meeting *domain.Meeting, task *domain.ProcessingTask) error {
	args := m.Called(ctx, meeting, task)
	return args.Error(0)
}

func (m *MockMeetingTaskTxRepository) DeleteMeetingCascade(ctx context.Context, meetingID, userID string) error {
	args := m.Called(ctx, meetingID, userID)
	return args.Error(0)
}

func (m *MockMeetingTaskTxRepository) UpdateStatuses(ctx context.Context, taskID, meetingID string, status domain.TaskStatus, errMsg string) error {
	args := m.Called(ctx, taskID, meetingID, status, errMsg)
	return args.Error(0)
}

func (m *MockMeetingTaskTxRepository) RetryMeetingTx(ctx context.Context, userID, meetingID string, newTask *domain.ProcessingTask) error {
	args := m.Called(ctx, userID, meetingID, newTask)
	return args.Error(0)
}

func TestMeetingService_GetMeeting_AccessDenied(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := new(MockMeetingTaskTxRepository)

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
	mockMeetingTx := new(MockMeetingTaskTxRepository)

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

func TestMeetingService_LoadMeetingWithTitle_Success(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := new(MockMeetingTaskTxRepository)

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	ctx := context.Background()
	mockMeetingTx.On("CreateMeetingWithTask", ctx, mock.AnythingOfType("*domain.Meeting"), mock.AnythingOfType("*domain.ProcessingTask")).Return(nil)

	meeting, task, err := service.LoadMeetingWithTitle(ctx, "user1", "/uploads/audio.ogg", "  Планерка  ")

	require.NoError(t, err)
	assert.Equal(t, "Планерка", meeting.Title)
	assert.Equal(t, "/uploads/audio.ogg", meeting.FileName)
	assert.Equal(t, meeting.ID, task.MeetingID)
	assert.Equal(t, domain.TaskStatusCreated, task.Status)
	mockMeetingTx.AssertExpectations(t)
}

func TestMeetingService_RenameMeeting_Success(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := new(MockMeetingTaskTxRepository)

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
	mockMeetingTx := new(MockMeetingTaskTxRepository)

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
	mockMeetingTx := new(MockMeetingTaskTxRepository)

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

func TestMeetingService_DeleteMeeting_RemovesFileAfterDBDelete(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := new(MockMeetingTaskTxRepository)

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	tmpFile := filepath.Join(t.TempDir(), "meeting.ogg")
	require.NoError(t, os.WriteFile(tmpFile, []byte("audio-bytes"), 0o600))

	ctx := context.Background()
	userID := "user1"
	meetingID := "meeting1"

	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(&domain.Meeting{
		ID:       meetingID,
		UserID:   userID,
		FileName: tmpFile,
	}, nil).Once()
	mockMeetingTx.On("DeleteMeetingCascade", ctx, meetingID, userID).Return(nil).Once()

	err := service.DeleteMeeting(ctx, userID, meetingID)

	require.NoError(t, err)
	assert.NoFileExists(t, tmpFile)
	mockMeetingRepo.AssertExpectations(t)
	mockMeetingTx.AssertExpectations(t)
}

func TestMeetingService_DeleteMeeting_DBError_KeepsFile(t *testing.T) {
	mockMeetingRepo := new(MockMeetingRepository)
	mockTaskRepo := new(MockTaskRepository)
	mockMeetingTx := new(MockMeetingTaskTxRepository)

	service := NewMeetingService(mockMeetingRepo, mockTaskRepo, mockMeetingTx)

	tmpFile := filepath.Join(t.TempDir(), "meeting.ogg")
	require.NoError(t, os.WriteFile(tmpFile, []byte("audio-bytes"), 0o600))

	ctx := context.Background()
	userID := "user1"
	meetingID := "meeting1"

	mockMeetingRepo.On("GetByIDAndUserID", ctx, meetingID, userID).Return(&domain.Meeting{
		ID:       meetingID,
		UserID:   userID,
		FileName: tmpFile,
	}, nil).Once()
	mockMeetingTx.On("DeleteMeetingCascade", ctx, meetingID, userID).Return(errors.New("db failure")).Once()

	err := service.DeleteMeeting(ctx, userID, meetingID)

	require.Error(t, err)
	assert.FileExists(t, tmpFile)
	mockMeetingRepo.AssertExpectations(t)
	mockMeetingTx.AssertExpectations(t)
}
