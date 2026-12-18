package zipout

import "fmt"

// MaxFolderFiles is the most files beneath the selected folders one zip of
// resources holds, from the portal and from manage_resource alike (#3153): the
// bound on the list a link records and a download walks, which bytes alone
// leave open for a folder of many small files. It matches the most members an
// extract files.
const MaxFolderFiles = 100_000

// FolderTooLarge refuses a folder holding n files, more than a zip holds.
func FolderTooLarge(folder string, n int) string {
	return fmt.Sprintf("A download holds up to 100,000 files beneath its folders. The folder %s holds %d. "+
		"Download its folders one at a time.", folder, n)
}
