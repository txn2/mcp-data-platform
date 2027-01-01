package notification

// kindCategory files every kind under the category whose label says what it
// is (#2906). The enqueue path files a row by its kind, so a trigger cannot
// put a kind under a category a person would not look for it in, and
// TestEveryKindHasACategory fails on a kind constant missing here, so a new
// kind cannot fall into a default.
var kindCategory = map[string]string{
	KindAsset:      CategoryShare,
	KindCollection: CategoryShare,
	KindPrompt:     CategoryShare,
	KindResource:   CategoryShare,
	KindSite:       CategoryShare,

	KindComment:           CategoryComment,
	KindFeedback:          CategoryComment,
	KindFeedbackReceived:  CategoryComment,
	KindThreadStatus:      CategoryComment,
	KindValidationRequest: CategoryComment,
	KindValidationAnswer:  CategoryComment,

	KindMention:  CategoryMention,
	KindBudget:   CategoryBudget,
	KindAssigned: CategoryAssigned,
	KindChat:     CategoryChat,

	KindApprovalRequest:  CategoryApproval,
	KindApprovalDecision: CategoryApproval,
	KindRequestHanded:    CategoryApproval,
	KindRequestReminder:  CategoryApproval,
	KindAccessRequest:    CategoryApproval,
	KindAccessDecision:   CategoryApproval,
	KindApprovalQueue:    CategoryApproval,
	KindInsightDecision:  CategoryApproval,

	KindScriptRun:              CategoryScriptRun,
	KindVendorLibraryUntrusted: CategoryScriptRun,

	KindConnectionAuth:       CategoryConnectionAuth,
	KindReviewQueue:          CategoryReviewQueue,
	KindVerificationExpiring: CategoryVerification,
	KindAssetGone:            CategoryMessage,
	KindChannel:              CategoryChannel,
	KindAlert:                CategoryAlert,
	KindMessage:              CategoryMessage,
	KindAddressAdded:         CategoryAccount,
}

// KindCategory returns the category kind is filed under, and false for a
// kind that is not one of the Kind constants.
func KindCategory(kind string) (string, bool) {
	c, ok := kindCategory[kind]
	return c, ok
}

// categoryFor is the category a row of payload p is filed under: its kind's,
// else the category the trigger named.
func categoryFor(p Payload, named string) string {
	if c, ok := kindCategory[p.Kind]; ok {
		return c
	}
	return named
}
