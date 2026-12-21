package local_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

func TestRepairRerunsTheFailingTestAcrossPrompts(t *testing.T) {
	t.Parallel()
	const source = "total.sh"
	const before = "price=$1\nshipping=$2\nprintf '%s\\n' \"$((price - shipping))\"\n"
	const after = "price=$1\nshipping=$2\nprintf '%s\\n' \"$((price + shipping))\"\n"
	const testScript = `actual=$(sh total.sh 5 2) || exit 2
if [ "$actual" != 7 ]; then
    printf 'total: got %s, want 7\n' "$actual"
    exit 1
fi
printf 'total: PASS\n'
`
	const red = "total: got 3, want 7\n[exit code 1]"
	const green = "total: PASS\n"

	test := contract.BashArgs{Command: "sh total_test.sh"}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "read", contract.ToolRead, contract.ReadArgs{Path: source})),
		testkit.ToolCalls(call(t, "test-before", contract.ToolBash, test)),
		testkit.Text("The test fails because shipping is subtracted."),
		testkit.ToolCalls(call(t, "fix", contract.ToolEdit, contract.EditArgs{
			Path: source, OldText: "price - shipping", NewText: "price + shipping",
		})),
		testkit.ToolCalls(call(t, "test-after", contract.ToolBash, test)),
		testkit.Text("The test passes."),
	)
	cfg, workspace := desk(t, model)
	path := filepath.Join(workspace, source)
	write(t, path, before)
	write(t, filepath.Join(workspace, "total_test.sh"), testScript)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	s.run(session.ID, "Inspect the script and reproduce the failing test.", model, 3)
	checkDayResults(t, model, before, red)
	checkDayFile(t, path, before)

	s.run(session.ID, "Fix the calculation and rerun the same test.", model, 6)
	checkDayResults(t, model, before, red, "Edited total.sh (+1 -1)", green)
	checkDayFile(t, path, after)
	checkDayFile(t, filepath.Join(workspace, "total_test.sh"), testScript)
}

func TestConvertInventoryToCSVKeepingTheSource(t *testing.T) {
	t.Parallel()
	const input = "inventory.tsv"
	const output = "inventory.csv"
	const tsv = "item\tquantity\napples\t2\npears, ripe\t5\n"
	const csv = "item,quantity\n\"apples\",2\n\"pears, ripe\",5\n"
	const command = `awk -F '\t' 'BEGIN { print "item,quantity" } NR > 1 { printf "\"%s\",%s\n", $1, $2 }' inventory.tsv > inventory.csv`
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "read-source", contract.ToolRead, contract.ReadArgs{Path: input})),
		testkit.ToolCalls(call(t, "convert", contract.ToolBash, contract.BashArgs{Command: command})),
		testkit.ToolCalls(call(t, "read-output", contract.ToolRead, contract.ReadArgs{Path: output})),
		testkit.Text("Converted the inventory to CSV."),
	)
	cfg, workspace := desk(t, model)
	write(t, filepath.Join(workspace, input), tsv)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	s.run(session.ID, "Convert inventory.tsv to inventory.csv and keep the source.", model, 4)
	checkDayResults(t, model, tsv, "", csv)
	checkDayFile(t, filepath.Join(workspace, output), csv)
	checkDayFile(t, filepath.Join(workspace, input), tsv)
}

func checkDayResults(t *testing.T, model *testkit.FakeModel, want ...string) {
	t.Helper()
	request, ok := model.LastRequest()
	if !ok {
		t.Fatal("the model received no requests")
	}
	if got := testkit.ToolResults(request); !slices.Equal(got, want) {
		t.Fatalf("tool results = %q, want %q", got, want)
	}
}

func checkDayFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s reads %q, want %q", path, got, want)
	}
}
