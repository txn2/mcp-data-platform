package storagecap

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorstStores(t *testing.T) {
	full, half, soon, late := 91.0, 50.0, 12.0, 400.0
	got := Worst(Report{Stores: []StoreView{
		{Name: "Database", PercentUsed: &half, DaysLeft: &soon}, {Name: "exports", PercentUsed: &full, DaysLeft: &late}, {Name: "unknown"},
	}})
	assert.Equal(t, "exports", got["used_percent"].Of)
	assert.Equal(t, "Database", got["days_left"].Of)
}

func TestCheckClusterReadsAnAddressThatIsNotSaved(t *testing.T) {
	v := volumeServer(t, 1000, 200, 800)
	m := master(t, strings.TrimPrefix(v.URL, "http://"))
	svc := &Service{d: Deps{HTTP: http.DefaultClient}}
	got, err := svc.CheckCluster(t.Context(), SeaweedFS{MasterURL: m.URL})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Servers)
	assert.EqualValues(t, 800, got.Free)

	var bad *InvalidClusterError
	_, err = svc.CheckCluster(t.Context(), SeaweedFS{})
	require.ErrorAs(t, err, &bad)
	_, err = svc.CheckCluster(t.Context(), SeaweedFS{MasterURL: "file:///etc/passwd"})
	require.ErrorAs(t, err, &bad)
}
