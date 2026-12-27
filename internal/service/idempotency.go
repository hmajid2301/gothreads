package service

import "errors"

var ErrRequestReplayed = errors.New("request already handled")
