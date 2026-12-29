package layouts

import (
	"fmt"
	"strconv"

	"gothreads/internal/buildversion"
)

func versionHeaders(v string) string {
	return fmt.Sprintf("{%s:%s}", strconv.Quote(buildversion.Header), strconv.Quote(v))
}
