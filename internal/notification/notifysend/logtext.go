package notifysend

import (
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
)

// LogText is a failed send as the log records it: with what the mail server
// answered, which the error itself leaves out (#3504).
func LogText(err error) string {
	return logsan.SanitizeForLog(mailfail.Raw(err))
}
