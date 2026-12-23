//go:build unit

package admin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPilotGroupFieldsNeverAcceptPricing(t *testing.T) {
	for _, tc := range []struct {
		create, valid bool
		body          string
	}{
		{true, true, `{"name":"demo","platform":"openai","autoAssignAccountsByRate":false,"autoAssignMaxRate":null}`},
		{false, true, `{"_revision":"a","autoAssignAccountsByRate":true,"autoAssignMaxRate":0.8}`},
		{false, false, `{"_revision":"a","autoAssignAccountsByRate":false,"rateMultiplier":4}`},
		{true, false, `{"name":"test","platform":"openai","autoAssignAccountsByRate":false,"rateMultiplier":0}`},
		{false, false, `{"_revision":"a","autoAssignAccountsByRate":true,"autoAssignMaxRate":-1}`},
		{true, false, `{"name":"demo","platform":"openai","autoAssignAccountsByRate":true,"autoAssignMaxRate":1,"rateMultiplier":1}`},
	} {
		var obj map[string]any
		require.NoError(t, pilotJSON(json.RawMessage(tc.body), &obj))
		require.Equal(t, tc.valid, pilotDynamicInput(obj, tc.create))
	}
}
