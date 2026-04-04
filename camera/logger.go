package camera

// Logger is a minimal structured logging interface for camera-adapters.
// Callers pass their own implementation (zerolog, slog, etc.).
type Logger interface {
	Info(msg string)
	Warn(msg string)
	Error(msg string)
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
	WithField(key, value string) Logger
	WithError(err error) Logger
}

// NopLogger returns a logger that discards all output.
func NopLogger() Logger { return nopLogger{} }

type nopLogger struct{}

func (nopLogger) Info(string)                       {}
func (nopLogger) Warn(string)                       {}
func (nopLogger) Error(string)                      {}
func (nopLogger) Infof(string, ...any)              {}
func (nopLogger) Warnf(string, ...any)              {}
func (nopLogger) Errorf(string, ...any)             {}
func (n nopLogger) WithField(string, string) Logger { return n }
func (n nopLogger) WithError(error) Logger          { return n }
