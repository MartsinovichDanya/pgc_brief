package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// mockProcessingService — мок сервиса обработки.
type mockProcessingService struct {
	processCount atomic.Int32
	delay        time.Duration
}

func (m *mockProcessingService) ProcessMeeting(_ context.Context, _ string) error {
	m.processCount.Add(1)
	if m.delay > 0 {
		time.Sleep(m.delay)
	}
	return nil
}

// mockTaskRepository — мок репозитория задач.
type mockTaskRepository struct{}

func (m *mockTaskRepository) Create(_ context.Context, _ *domain.ProcessingTask) error {
	return nil
}

func (m *mockTaskRepository) GetByMeetingID(_ context.Context, _ string) (*domain.ProcessingTask, error) {
	return nil, nil
}

func (m *mockTaskRepository) GetByID(_ context.Context, _ string) (*domain.ProcessingTask, error) {
	return nil, nil
}

func (m *mockTaskRepository) UpdateStatus(_ context.Context, _ string, _ domain.TaskStatus, _ string) error {
	return nil
}

func (m *mockTaskRepository) GetByStatus(_ context.Context, _ domain.TaskStatus) ([]domain.ProcessingTask, error) {
	return nil, nil
}

func TestWorkerPool_ConcurrentProcessing(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 100 * time.Millisecond}
	mockRepo := &mockTaskRepository{}

	pool := NewPool(3, 10, mockSvc, mockRepo, logger)
	pool.Start()
	defer pool.Shutdown()

	for i := 0; i < 10; i++ {
		submitErr := pool.Submit(TaskItem{TaskID: "task"})
		require.NoError(t, submitErr)
	}

	time.Sleep(2 * time.Second)
	assert.Equal(t, int32(10), mockSvc.processCount.Load())
}

func TestWorkerPool_GracefulShutdown(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 50 * time.Millisecond}
	mockRepo := &mockTaskRepository{}

	pool := NewPool(2, 5, mockSvc, mockRepo, logger)
	pool.Start()

	for i := 0; i < 5; i++ {
		pool.Submit(TaskItem{TaskID: "task"})
	}

	pool.Shutdown()
	time.Sleep(100 * time.Millisecond)
}
