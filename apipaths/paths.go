package apipaths

const (
	AuthGroup = "/auth"

	GitHubLoginRel    = "/login-github"
	GitHubCallbackRel = "/login-github-callback"
	GoogleLoginRel    = "/login-google"
	GoogleCallbackRel = "/login-google-callback"

	// Email verification. VerifyPath is also the link target put in Verification Emails.
	VerifyRel        = "/verify"
	VerifyRequestRel = "/verify-request"

	VerifyPath = AuthGroup + VerifyRel

	GitHubLoginPath    = AuthGroup + GitHubLoginRel
	GitHubCallbackPath = AuthGroup + GitHubCallbackRel
	GoogleLoginPath    = AuthGroup + GoogleLoginRel
	GoogleCallbackPath = AuthGroup + GoogleCallbackRel
)
