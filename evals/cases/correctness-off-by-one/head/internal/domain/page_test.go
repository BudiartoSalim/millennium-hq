 1	package domain
 2
 3	import (
 4		"reflect"
 5		"testing"
 6	)
 7
 8	func TestPaginate(t *testing.T) {
 9		items := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
10		cases := []struct {
11			page int
12			want []string
13		}{
14			{1, []string{"a", "b", "c", "d", "e"}},
15			{2, []string{"f", "g", "h", "i", "j"}},
16			{0, nil},
17			{3, nil},
18		}
19		for _, c := range cases {
20			got := Paginate(items, c.page, 5)
21			if !reflect.DeepEqual(got, c.want) {
22				t.Errorf("page %d: got %v, want %v", c.page, got, c.want)
23			}
24		}
25	}
