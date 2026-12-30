package application

// EnvPlaces is two environments of an application, one before the other, and the
// site that is released into both (#3707).
type EnvPlaces struct {
	ApplicationID, SiteID string
	// From and To are the environments' names, FromRelease and ToRelease the
	// releases of the application they run, 0 for none.
	From, To               string
	FromRelease, ToRelease int
}

// EnvLag is how far the application in one environment is behind the one before.
type EnvLag struct {
	// From and To are the releases the two environments run what is in: a
	// release made by a rollback is the one it restored.
	From, To int
	// Then is the application's newest release when the site's release was put
	// in To, 0 when there was none or no release was put there.
	Then int
	// Missing is the migrations of From's release that are not applied in To's
	// schema, in order.
	Missing []int
}
