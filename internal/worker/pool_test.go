package worker

import (
	"context"
	"fmt"
	"sync"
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

func (m *mockProcessingService) ProcessMeeting(ctx context.Context, _ string) error {
	m.processCount.Add(1)
	if m.delay > 0 {
		select {
		case <-time.After(m.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// mockTaskRepository — потокобезопасный мок репозитория задач.
type mockTaskRepository struct {
	mu    sync.Mutex
	tasks []domain.ProcessingTask
}

func (m *mockTaskRepository) Create(_ context.Context, task *domain.ProcessingTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks = append(m.tasks, *task)
	return nil
}

func (m *mockTaskRepository) GetByMeetingID(_ context.Context, meetingID string) (*domain.ProcessingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tasks {
		if m.tasks[i].MeetingID == meetingID {
			t := m.tasks[i]
			return &t, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockTaskRepository) GetByID(_ context.Context, id string) (*domain.ProcessingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tasks {
		if m.tasks[i].ID == id {
			t := m.tasks[i]
			return &t, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockTaskRepository) UpdateStatus(_ context.Context, id string, status domain.TaskStatus, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tasks {
		if m.tasks[i].ID == id {
			m.tasks[i].Status = status
			m.tasks[i].Error = errMsg
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *mockTaskRepository) GetByStatus(_ context.Context, status domain.TaskStatus) ([]domain.ProcessingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []domain.ProcessingTask
	for i := range m.tasks {
		if m.tasks[i].Status == status {
			res = append(res, m.tasks[i])
		}
	}
	return res, nil
}

func (m *mockTaskRepository) ClaimPending(ctx context.Context, limit int) ([]domain.ProcessingTask, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if limit <= 0 {
		return nil, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	var claimed []domain.ProcessingTask
	for i := range m.tasks {
		if m.tasks[i].Status == domain.TaskStatusCreated {
			m.tasks[i].Status = domain.TaskStatusProcessing
			claimed = append(claimed, m.tasks[i])
			if len(claimed) >= limit {
				break
			}
		}
	}
	return claimed, nil
}

type statusUpdateCall struct {
	taskID    string
	meetingID string
	status    domain.TaskStatus
}

// mockMeetingTaskTx — мок транзакционного репозитория для синхронного обновления статусов задачи и встречи.
type mockMeetingTaskTx struct {
	taskRepo        *mockTaskRepository
	mu              sync.Mutex
	meetingStatuses map[string]string
	calls           []statusUpdateCall
}

func newMockMeetingTaskTx(taskRepo *mockTaskRepository) *mockMeetingTaskTx {
	return &mockMeetingTaskTx{
		taskRepo:        taskRepo,
		meetingStatuses: make(map[string]string),
	}
}

func (m *mockMeetingTaskTx) CreateMeetingWithTask(_ context.Context, _ *domain.Meeting, _ *domain.ProcessingTask) error {
	return nil
}

func (m *mockMeetingTaskTx) DeleteMeetingCascade(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockMeetingTaskTx) UpdateStatuses(ctx context.Context, taskID, meetingID string, status domain.TaskStatus, errMsg string) error {
	if err := m.taskRepo.UpdateStatus(ctx, taskID, status, errMsg); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.meetingStatuses[meetingID] = string(status)
	m.calls = append(m.calls, statusUpdateCall{
		taskID:    taskID,
		meetingID: meetingID,
		status:    status,
	})
	return nil
}

func (m *mockMeetingTaskTx) RetryMeetingTx(_ context.Context, _, _ string, _ *domain.ProcessingTask) error {
	return nil
}

func TestWorkerPool_ConcurrentProcessing(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 50 * time.Millisecond}
	mockRepo := &mockTaskRepository{}
	mockTx := newMockMeetingTaskTx(mockRepo)

	pool := NewPool(3, 10, mockSvc, mockRepo, mockTx, logger)
	pool.Start()
	defer pool.Shutdown()

	for i := 0; i < 10; i++ {
		submitErr := pool.Submit(TaskItem{TaskID: fmt.Sprintf("task-%d", i)})
		require.NoError(t, submitErr)
	}

	require.Eventually(t, func() bool {
		return mockSvc.processCount.Load() == 10
	}, 3*time.Second, 20*time.Millisecond)
}

func TestWorkerPool_PollsFromDB_WithBoundedQueue(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 30 * time.Millisecond}
	mockRepo := &mockTaskRepository{}
	mockTx := newMockMeetingTaskTx(mockRepo)

	for i := 0; i < 7; i++ {
		require.NoError(t, mockRepo.Create(context.Background(), &domain.ProcessingTask{
			ID:        fmt.Sprintf("db-task-%d", i),
			MeetingID: fmt.Sprintf("db-meeting-%d", i),
			Status:    domain.TaskStatusCreated,
		}))
	}

	pool := NewPool(2, 2, mockSvc, mockRepo, mockTx, logger)
	pool.Start()
	defer pool.Shutdown()

	pool.Notify()

	require.Eventually(t, func() bool {
		return mockSvc.processCount.Load() == 7
	}, 3*time.Second, 20*time.Millisecond)
}

func TestWorkerPool_RecoverPendingTasks(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 20 * time.Millisecond}
	mockRepo := &mockTaskRepository{}
	mockTx := newMockMeetingTaskTx(mockRepo)

	nonTerminal := []domain.TaskStatus{
		domain.TaskStatusCreated,
		domain.TaskStatusProcessing,
		domain.TaskStatusTranscribed,
		domain.TaskStatusSummarized,
	}
	for i, st := range nonTerminal {
		meetingID := fmt.Sprintf("meeting-%d", i)
		mockTx.meetingStatuses[meetingID] = string(st)
		require.NoError(t, mockRepo.Create(context.Background(), &domain.ProcessingTask{
			ID:        fmt.Sprintf("pending-%d", i),
			MeetingID: meetingID,
			Status:    st,
		}))
	}

	// Терминальные задачи не должны попасть в обработку и менять статус встречи.
	for i, st := range []domain.TaskStatus{domain.TaskStatusCompleted, domain.TaskStatusFailed} {
		meetingID := fmt.Sprintf("terminal-meeting-%d", i)
		mockTx.meetingStatuses[meetingID] = string(st)
		require.NoError(t, mockRepo.Create(context.Background(), &domain.ProcessingTask{
			ID:        fmt.Sprintf("terminal-%d", i),
			MeetingID: meetingID,
			Status:    st,
		}))
	}

	pool := NewPool(2, 6, mockSvc, mockRepo, mockTx, logger)
	require.NoError(t, pool.RecoverPendingTasks(context.Background()))

	// Сразу после RecoverPendingTasks статусы встреч (и задач) сброшены в created.
	for i := range nonTerminal {
		meetingID := fmt.Sprintf("meeting-%d", i)
		assert.Equal(t, string(domain.TaskStatusCreated), mockTx.meetingStatuses[meetingID])
	}
	// Были сброшены именно 3 промежуточных задачи: processing, transcribed, summarized.
	assert.Len(t, mockTx.calls, 3)

	pool.Start()
	defer pool.Shutdown()

	require.Eventually(t, func() bool {
		return mockSvc.processCount.Load() == int32(len(nonTerminal))
	}, 2*time.Second, 20*time.Millisecond)

	// Убеждаемся, что терминальные задачи и их встречи не изменили статус.
	for i, st := range []domain.TaskStatus{domain.TaskStatusCompleted, domain.TaskStatusFailed} {
		task, err := mockRepo.GetByID(context.Background(), fmt.Sprintf("terminal-%d", i))
		require.NoError(t, err)
		assert.Equal(t, st, task.Status)
		assert.Equal(t, string(st), mockTx.meetingStatuses[fmt.Sprintf("terminal-meeting-%d", i)])
	}
}

func TestWorkerPool_GracefulShutdown_CompletesAcceptedTasks(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 50 * time.Millisecond}
	mockRepo := &mockTaskRepository{}
	mockTx := newMockMeetingTaskTx(mockRepo)

	pool := NewPool(2, 5, mockSvc, mockRepo, mockTx, logger)
	pool.Start()

	for i := 0; i < 5; i++ {
		require.NoError(t, pool.Submit(TaskItem{TaskID: fmt.Sprintf("task-%d", i)}))
	}

	pool.Shutdown()
	assert.Equal(t, int32(5), mockSvc.processCount.Load())
}

func TestWorkerPool_ShutdownTimeout_CancelsLongRunningTasks(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 5 * time.Second}
	mockRepo := &mockTaskRepository{}
	mockTx := newMockMeetingTaskTx(mockRepo)

	pool := NewPool(1, 2, mockSvc, mockRepo, mockTx, logger)
	pool.Start()

	require.NoError(t, pool.Submit(TaskItem{TaskID: "slow-task"}))

	require.Eventually(t, func() bool {
		return mockSvc.processCount.Load() == 1
	}, time.Second, 10*time.Millisecond)

	start := time.Now()
	pool.ShutdownWithTimeout(80 * time.Millisecond)
	elapsed := time.Since(start)

	assert.Less(t, elapsed, time.Second)
}

func TestWorkerPool_ConcurrentSubmitAndShutdown(t *testing.T) {
	defer goleak.VerifyNone(t)

	logger, _ := zap.NewDevelopment()
	mockSvc := &mockProcessingService{delay: 5 * time.Millisecond}
	mockRepo := &mockTaskRepository{}
	mockTx := newMockMeetingTaskTx(mockRepo)

	pool := NewPool(4, 16, mockSvc, mockRepo, mockTx, logger)
	pool.Start()

	const producers = 12
	var wg sync.WaitGroup
	stopProducers := make(chan struct{})

	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(pid int) {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stopProducers:
					return
				default:
					err := pool.Submit(TaskItem{TaskID: fmt.Sprintf("p%d-t%d", pid, i)})
					if err != nil {
						time.Sleep(time.Millisecond)
					}
				}
			}
		}(p)
	}

	time.Sleep(25 * time.Millisecond)
	assert.NotPanics(t, func() {
		pool.Shutdown()
	})

	close(stopProducers)
	wg.Wait()

	assert.NotPanics(t, func() {
		pool.Shutdown()
		err := pool.Submit(TaskItem{TaskID: "after-shutdown"})
		assert.Error(t, err)
	})
}
