 1	package application
 2	
 3	import (
 4		"context"
 5		"errors"
 6		"fmt"
 7		"strings"
 8		"unicode"
 9	
10		"example.com/pollbox/internal/domain"
11	)
12	
13	// ImportPolls creates one poll per title, in order, and stops at the first bad one.
14	func (s *Service) ImportPolls(ctx context.Context, owner domain.UserID, titles []string) error {
15		for i, raw := range titles {
16			name, err := checkImportedTitle(raw)
17			if err != nil {
18				return fmt.Errorf("title %d: %w", i+1, err)
19			}
20			if err := s.store.SavePoll(ctx, domain.Poll{Owner: owner, Title: name}); err != nil {
21				return fmt.Errorf("saving title %d: %w", i+1, err)
22			}
23		}
24		return nil
25	}
26	
27	// checkImportedTitle cleans up a title from an import and rejects a bad one.
28	func checkImportedTitle(raw string) (string, error) {
29		name := strings.TrimSpace(raw)
30		if len(name) == 0 {
31			return "", errors.New("missing title")
32		}
33		if len([]rune(name)) > 120 {
34			return "", errors.New("title over 120 characters")
35		}
36		for _, char := range name {
37			if unicode.IsControl(char) {
38				return "", errors.New("control character in title")
39			}
40		}
41		return name, nil
42	}
