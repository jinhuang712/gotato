package harness

import (
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/host"
)

// The words the contract gives a Client are the ones the runtime answers with.
func TestTheContractSpellsTheRuntimesWords(t *testing.T) {
	for _, word := range []struct{ contract, runtime string }{
		{contract.RuntimeCodeCannotResume, string(host.CodeCannotResume)},
		{contract.RuntimeCodeDraining, string(host.CodeDraining)},
		{contract.RuntimeWhyDraining, host.NewReconnect("draining").Why},
		{contract.RuntimeHeaderWriter, httpapi.WriterHeader},
		{contract.RuntimeHeaderEpoch, httpapi.RecordEpochHeader},
	} {
		if word.contract != word.runtime {
			t.Errorf("the contract says %q, the runtime %q", word.contract, word.runtime)
		}
	}
}
