// Package db has the necessary details on the pocketbase db implementation, migration and other stuff
package db

// UsersCollection is pocketbase's built-in auth collection (created
// automatically by its system migrations on bootstrap). Registered users
// authenticate against it to manage feeds; see pkg/api/auth.
const UsersCollection = "users"

// FeedsCollection holds each configured feed: the user-given unique name it
// is served under, the upstream feed URL, and the last successfully fetched
// content.
const FeedsCollection = "feeds"

// FetchStatus is the outcome of the most recent attempt to refresh a feed.
type FetchStatus = string

const (
	FetchStatusPending FetchStatus = "pending"
	FetchStatusSuccess FetchStatus = "success"
	FetchStatusError   FetchStatus = "error"
)

// FetchStatuses is the predefined list of allowed fetch statuses, backing the
// `last_status` select field on the FeedsCollection.
var FetchStatuses = []string{
	FetchStatusPending,
	FetchStatusSuccess,
	FetchStatusError,
}
