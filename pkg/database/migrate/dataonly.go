package migrate

// lastWithoutNote is the last file that a release applied which kept no note of
// the file it runs (internal/migrateyield). It never changes.
const lastWithoutNote = 345

// dataOnly are the files that change rows and nothing of the schema, so that a
// database does not show whether one of them ran. true says that it finds
// nothing left to change when it runs again, which is so for all of them.
// Only files up to lastWithoutNote are asked for.
var dataOnly = map[uint]bool{
	9: true, 50: true, 56: true, 78: true, 87: true, 109: true, 111: true, 124: true, 138: true, 139: true, 141: true, 162: true, 172: true, 182: true,
	199: true, 264: true, 289: true, 298: true, 302: true,
}
