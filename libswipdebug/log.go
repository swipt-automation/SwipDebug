package libswipdebug

import "github.com/swipt-automation/SwipDebug/internal/log"

const (
	LogLevelError = int32(log.LevelError)
	LogLevelWarn  = int32(log.LevelWarn)
	LogLevelInfo  = int32(log.LevelInfo)
	LogLevelDebug = int32(log.LevelDebug)
)

type LogHandler interface {
	Log(level int32, message string)
}

func SetLogHandler(handler LogHandler, maximumLevel int32) {
	log.SetOutput(log.Level(maximumLevel), func(level log.Level, message string) { handler.Log(int32(level), message) })
}
