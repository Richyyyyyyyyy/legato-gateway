package protocol

import (
	"testing"
)

func TestOpeningPhaseCannotReleaseAnotherResult(t *testing.T) {
	x := phased(t)
	x.Protocol.Response.Result = "rows.0.answer"
	x.Protocol.Response.Finish = "rows.0.status"
	if err := x.Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	head := `{"kind":"begin","data":{"m":"native","rows":[{"answer":[],"status":null},{"answer":[{"format":"plain","word":"premature"}],"status":"ok"}],"bill":{"new":20,"read":80,"out":1}}}`
	_, visible, err := playPhases(x, head, openBlock, word, closeBlock, done, phaseEnd)
	if err == nil || len(visible) != 0 {
		t.Fatal("released an uninspected result", visible)
	}
}

func TestBufferedBlocksHaveExactlyTwoDistinctFields(t *testing.T) {
	x := phased(t)
	body := []byte(`{"m":"native","answer":[{"format":"plain","word":"text","action":{}}],"status":"ok","bill":{"new":1,"read":0,"out":1}}`)
	if _, err := x.Response(body); err == nil {
		t.Fatal("undeclared action in a text-only block")
	}
	x.Protocol.Stream.Blocks.OpenGuard.Path = "block.word"
	if err := x.Protocol.Validate(); err == nil {
		t.Fatal("block type interpreted as text")
	}
}
