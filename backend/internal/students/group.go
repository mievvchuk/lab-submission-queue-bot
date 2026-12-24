package students

import (
	"cmp"
	"context"
	"slices"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

// Member — одногрупник. Telegram ID та оцінок тут немає навмисно.
type Member struct {
	Name     string
	Subgroup int
	Role     string
	Me       bool
}

// Group повертає склад групи в алфавітному порядку.
func (s *Service) Group(ctx context.Context, viewer Student) ([]Member, error) {
	users, err := s.Roster(ctx)
	if err != nil {
		return nil, err
	}
	admins, err := s.base.ListAdmins(ctx)
	if err != nil {
		return nil, err
	}
	roles := map[int64]string{}
	for _, admin := range admins {
		if admin.Role != nil {
			roles[admin.TelegramID] = Roles[*admin.Role]
		}
	}
	members := make([]Member, len(users))
	for i, user := range users {
		member := s.student(user)
		members[i] = Member{Name: member.Name, Subgroup: member.Subgroup, Role: roles[user.TelegramID], Me: user.ID == viewer.ID}
	}
	return members, nil
}

// Roster — усі чинні студенти, упорядковані за абеткою.
func (s *Service) Roster(ctx context.Context) ([]db.User, error) {
	users, err := s.base.ListUsers(ctx)
	slices.SortFunc(users, func(a, b db.User) int {
		return cmp.Or(catalog.CompareUkrainian(a.FullName, b.FullName), cmp.Compare(a.ID, b.ID))
	})
	return users, err
}
