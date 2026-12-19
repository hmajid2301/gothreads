package processors

import (
	"errors"

	"github.com/riverqueue/river"

	"gothreads/internal/service"
)

func riverOutcome(err error) error {
	switch {
	case err == nil, errors.Is(err, service.ErrJobOutcomeWrite):
		return err
	case errors.Is(err, service.ErrJobPermanent), errors.Is(err, service.ErrJobNeedsHelp):
		return river.JobCancel(err)
	default:
		return err
	}
}
