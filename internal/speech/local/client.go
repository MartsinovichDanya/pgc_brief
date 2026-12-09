package local

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Client — реализация speech.Client для локального распознавания речи (whisper.cpp / Vosk).
type Client struct {
	engine    string
	modelPath string
}

// NewClient создаёт новый клиент локального распознавания.
func NewClient(engine, modelPath string) (*Client, error) {
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "" {
		eng = "whisper"
	}

	switch eng {
	case "whisper", "whisper.cpp", "vosk":
	default:
		return nil, fmt.Errorf("unsupported local speech engine %q (supported: whisper, vosk)", engine)
	}

	modelPath = strings.TrimSpace(modelPath)
	if modelPath == "" {
		return nil, fmt.Errorf("model path is required for local speech recognition")
	}

	return &Client{
		engine:    eng,
		modelPath: modelPath,
	}, nil
}

// Transcribe выполняет локальное распознавание речи.
func (c *Client) Transcribe(ctx context.Context, audioPath string) (string, error) {
	info, err := os.Stat(audioPath)
	if err != nil {
		return "", fmt.Errorf("stat audio file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("audio path is a directory: %s", audioPath)
	}

	tmpDir, err := os.MkdirTemp("", "local_speech_*")
	if err != nil {
		return "", fmt.Errorf("create temp dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpDir)
	}()

	switch c.engine {
	case "whisper", "whisper.cpp":
		return c.transcribeWhisperCpp(ctx, audioPath, tmpDir)
	case "vosk":
		return c.transcribeVosk(ctx, audioPath, tmpDir)
	default:
		return "", fmt.Errorf("unsupported local speech engine: %s", c.engine)
	}
}

func (c *Client) transcribeWhisperCpp(ctx context.Context, audioPath, tmpDir string) (string, error) {
	binPath, ok := findExecutable("whisper-cli", "whisper-cpp", "main")
	if !ok {
		return "", fmt.Errorf("whisper.cpp executable not found in PATH (expected whisper-cli, whisper-cpp, or main)")
	}

	modelInfo, err := os.Stat(c.modelPath)
	if err != nil {
		return "", fmt.Errorf("whisper model not found at %s: %w", c.modelPath, err)
	}
	if modelInfo.IsDir() {
		return "", fmt.Errorf("whisper model path must be a .bin file, got directory: %s", c.modelPath)
	}

	wavPath, err := prepareWAV(ctx, audioPath, tmpDir)
	if err != nil {
		return "", err
	}

	outPrefix := filepath.Join(tmpDir, "transcript")
	args := []string{
		"-m", c.modelPath,
		"-f", wavPath,
		"-l", "auto",
		"-nt",
		"-np",
		"-otxt",
		"-of", outPrefix,
	}

	if runErr := runCommand(ctx, binPath, args...); runErr != nil {
		return "", fmt.Errorf("whisper.cpp failed: %w", runErr)
	}

	txtBytes, err := os.ReadFile(outPrefix + ".txt")
	if err != nil {
		return "", fmt.Errorf("read whisper.cpp output file: %w", err)
	}

	return strings.TrimSpace(string(txtBytes)), nil
}

func (c *Client) transcribeVosk(ctx context.Context, audioPath, tmpDir string) (string, error) {
	binPath, ok := findExecutable("vosk-transcriber")
	if !ok {
		return "", fmt.Errorf("vosk-transcriber not found in PATH (install via: pip install vosk)")
	}

	outFile := filepath.Join(tmpDir, "transcript.txt")
	args := []string{
		"-i", audioPath,
		"-o", outFile,
		"--log-level", "error",
	}

	if _, statErr := os.Stat(c.modelPath); statErr == nil {
		args = append(args, "-m", c.modelPath)
	} else if !strings.ContainsAny(c.modelPath, `/\`) {
		args = append(args, "-n", c.modelPath)
	} else {
		return "", fmt.Errorf("vosk model not found at %s: %w", c.modelPath, statErr)
	}

	if runErr := runCommand(ctx, binPath, args...); runErr != nil {
		return "", fmt.Errorf("vosk-transcriber failed: %w", runErr)
	}

	txtBytes, err := os.ReadFile(outFile)
	if err != nil {
		return "", fmt.Errorf("read vosk output file: %w", err)
	}

	return strings.TrimSpace(string(txtBytes)), nil
}

// prepareWAV конвертирует аудио в 16kHz mono 16-bit PCM WAV, если в системе есть ffmpeg.
func prepareWAV(ctx context.Context, audioPath, tmpDir string) (string, error) {
	ffmpegPath, hasFFmpeg := findExecutable("ffmpeg")
	if !hasFFmpeg {
		if strings.EqualFold(filepath.Ext(audioPath), ".wav") {
			return audioPath, nil
		}
		return "", fmt.Errorf("ffmpeg not found in PATH (required to convert %s to 16kHz wav)", filepath.Ext(audioPath))
	}

	outWAV := filepath.Join(tmpDir, "audio_16k.wav")
	args := []string{
		"-y",
		"-hide_banner",
		"-loglevel", "error",
		"-i", audioPath,
		"-ar", "16000",
		"-ac", "1",
		"-c:a", "pcm_s16le",
		outWAV,
	}

	if err := runCommand(ctx, ffmpegPath, args...); err != nil {
		return "", fmt.Errorf("ffmpeg conversion failed: %w", err)
	}

	return outWAV, nil
}

func findExecutable(names ...string) (string, bool) {
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path, true
		}
	}
	return "", false
}

func runCommand(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errOut := strings.TrimSpace(stderr.String())
		if errOut == "" {
			errOut = strings.TrimSpace(stdout.String())
		}
		if errOut != "" {
			return fmt.Errorf("%w: %s", err, errOut)
		}
		return err
	}
	return nil
}
