package handlers

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitOuterwearTypes(t *testing.T) {
	t.Parallel()

	field, ok := reflect.TypeFor[updateItemRequest]().FieldByName("OuterwearType")
	require.True(t, ok)
	_, list, ok := strings.Cut(field.Tag.Get("validate"), "oneof=")
	require.True(t, ok)

	assert.Equal(t, service.OuterwearTypes, strings.Fields(list))
}
