package logger

import (
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func newLogger(env string, output zapcore.WriteSyncer) *zap.Logger {
	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.TimeKey = "time"
	encoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	encoderConfig.EncodeDuration = zapcore.StringDurationEncoder
	encoder := zapcore.NewJSONEncoder(encoderConfig)
	level := zap.InfoLevel
	if env != "production" {
		encoderConfig = zap.NewDevelopmentEncoderConfig()
		encoder = zapcore.NewConsoleEncoder(encoderConfig)
		level = zap.DebugLevel
	}
	return zap.New(zapcore.NewCore(encoder, zapcore.Lock(output), level),
		zap.AddCaller(), zap.AddStacktrace(zap.ErrorLevel))
}

func New(env string) *zap.Logger {
	log := newLogger(env, zapcore.AddSync(os.Stdout))
	zap.ReplaceGlobals(log)
	zap.RedirectStdLog(log)
	return log
}

// NewCLI keeps machine-readable command output on stdout and writes logs to stderr.
func NewCLI() *zap.Logger {
	log := newLogger("production", zapcore.AddSync(os.Stderr))
	zap.ReplaceGlobals(log)
	zap.RedirectStdLog(log)
	return log
}
