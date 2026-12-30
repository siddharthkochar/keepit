package app

import (
	"log"

	"keepit/internal/accounts"
)

// shareChanged tells the people an owner shares with to load again. With end the
// item is private or gone, and its own shares are removed.
func (a *App) shareChanged(owner, item string, end bool) {
	people := a.accounts.SharePeople(owner) // before the removal, which would lose them
	if end {
		if err := a.accounts.EndShares(owner, accounts.ShareItem, item); err != nil {
			log.Println("shares:", err)
		}
	}
	for _, person := range people {
		a.events.Publish(person, "shared", struct{}{})
	}
}
