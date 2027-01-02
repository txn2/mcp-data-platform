//go:build integration

package chat

// SQLSamples is the statements that reach the database through a function that runs
// more than one, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{
		"after": afterSQL, "before": beforeSQL, "latest": latestSQL, "by_ids": byIDsSQL, "thread": threadSQL, "since": sinceSQL, "news": newsSQL,
		"list": listSQL, "one": oneSQL, "these": theseSQL, "files_of": filesOfSQL, "files_here": filesHereSQL,
		"begin": beginChatSQL, "change": changeChatSQL, "insert": insertSQL, "bump": bumpSQL, "name": nameSQL, "unname": unnameSQL, "wrote": wroteSQL,
		"edit": editSQL, "delete": deleteSQL, "forget": forgetSQL, "level": levelSQL, "attach_library": attachLibrarySQL, "join": joinSQL, "untell": untellSQL,
		"react": giveReactionSQL, "unreact": takeReactionSQL,
	}
}
