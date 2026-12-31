package app

// Operations with access level "user" that need no ownership test, with the
// reason. An operation belongs here only if it cannot return or change records
// of another user, whatever the request contains.
var ownershipExemptions = map[string]string{
	"MeApi_get": "Takes no input and only returns the signed-in user.",
}
