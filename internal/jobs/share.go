package jobs

import (
	"log"
	"slices"

	"keepit/internal/accounts"
	"keepit/internal/store"
)

// sharing adds to the owner's view who sees the item and which shared tags wait
// for an answer.
func (m *Manager) sharing(owner string, v *store.View) {
	if v.Hidden || v.TrashedAt != nil {
		return
	}
	for _, person := range m.Accounts.SharedWith(owner) {
		switch _, err := m.Store.SharedOwner(person.ID, v.ID); err {
		case nil:
			v.SharedWith = append(v.SharedWith, person.Name)
		case store.ErrNotFound:
		default:
			log.Println("sharing:", err)
		}
	}
	tags := m.Accounts.SharedTargets(owner, accounts.ShareTag)
	if len(tags) == 0 {
		return
	}
	answered, err := m.Store.Answered(v.ID)
	if err != nil {
		log.Println("sharing:", err)
		return
	}
	for _, tag := range v.Tags {
		if len(tags[tag]) == 0 || slices.Contains(answered, tag) {
			continue
		}
		ask := store.Ask{Tag: tag}
		for _, person := range tags[tag] {
			ask.People = append(ask.People, person.Name)
		}
		v.Ask = append(v.Ask, ask)
	}
}
