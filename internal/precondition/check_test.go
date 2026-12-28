package precondition

import "testing"

func TestCheckIsBoundToPolicyAndOperation(t *testing.T) {
	a, b := new(1), new(1)
	ctx := Checked(t.Context(), a, "write")
	if Matches(t.Context(), a, "write") || !Matches(ctx, a, "write") || Matches(ctx, b, "write") || Matches(ctx, a, "other") {
		t.Fatal("invalid binding")
	}
}
