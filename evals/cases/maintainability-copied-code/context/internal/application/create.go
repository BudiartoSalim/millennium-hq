 1	package application
 2	
 3	import (
 4		"context"
 5		"fmt"
 6	
 7		"example.com/pollbox/internal/domain"
 8	)
 9	
10	// CreatePoll creates a poll for its owner.
11	func (s *Service) CreatePoll(ctx context.Context, owner domain.UserID, title string) error {
12		clean, err := domain.ValidateTitle(title)
13		if err != nil {
14			return err
15		}
16		if err := s.store.SavePoll(ctx, domain.Poll{Owner: owner, Title: clean}); err != nil {
17			return fmt.Errorf("saving the poll: %w", err)
18		}
19		return nil
20	}
