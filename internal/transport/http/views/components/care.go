package components

import (
	"fmt"

	"gothreads/internal/service"
)

func CareNote(c service.CareItem) string {
	wears := "1 wear"
	if c.Wears != 1 {
		wears = fmt.Sprintf("%d wears", c.Wears)
	}
	if c.LastRepairOn == nil {
		return fmt.Sprintf("%s, never repaired", wears)
	}
	return fmt.Sprintf("%s since a repair in %s", wears, c.LastRepairOn.Format("Jan 2006"))
}
