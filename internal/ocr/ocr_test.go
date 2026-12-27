package ocr

import (
	"testing"
)

func TestParseWinRTOCRJSONSingleAndArrayAndOffsetSanitize(t *testing.T) {
	singleRaw := []byte(`{"text":"  Save\tFile ","x":10,"y":20,"width":80,"height":24,"confidence":0.95}`)
	blocks, err := ParseWinRTOCRJSON(singleRaw)
	if err != nil || len(blocks) != 1 {
		t.Fatalf("ParseWinRTOCRJSON single: len=%d err=%v", len(blocks), err)
	}
	sanitized := SanitizeBlocks(blocks, 100, 200, 10)
	if len(sanitized) != 1 || sanitized[0].Text != "Save File" || sanitized[0].CenterX != 150 || sanitized[0].CenterY != 232 {
		t.Fatalf("SanitizeBlocks mismatch: %+v", sanitized)
	}

	arrRaw := []byte(`[{"text":"Export STEP","x":4,"y":8,"width":60,"height":16,"confidence":0.9}]`)
	blocks, err = ParseWinRTOCRJSON(arrRaw)
	if err != nil || len(blocks) != 1 || blocks[0].Text != "Export STEP" {
		t.Fatalf("ParseWinRTOCRJSON array: %+v err=%v", blocks, err)
	}
}

func TestParseVisionJSONBottomLeftFlip(t *testing.T) {
	raw := []byte(`[{"text":"Build","x":0.25,"y":0.75,"width":0.5,"height":0.1,"confidence":0.98}]`)
	blocks, err := ParseVisionJSON(raw, 1000, 400)
	if err != nil || len(blocks) != 1 {
		t.Fatalf("ParseVisionJSON: %+v err=%v", blocks, err)
	}
	b := blocks[0]
	// y=0.75, h=0.10 from bottom => top = 1 - 0.85 = 0.15 => 60px
	if b.X != 250 || b.Y != 60 || b.Width != 500 || b.Height != 40 {
		t.Fatalf("Vision Y-flip mismatch: %+v", b)
	}
}

func TestParseTesseractTSVGroupsLineBoxes(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t10\t20\t40\t16\t92\tRun\n" +
		"5\t1\t1\t1\t1\t2\t55\t22\t50\t16\t88\tTests\n" +
		"5\t1\t1\t1\t2\t1\t10\t50\t70\t18\t95\tPassed\n"
	blocks := ParseTesseractTSV(tsv)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 lines, got %+v", blocks)
	}
	if blocks[0].Text != "Run Tests" || blocks[0].X != 10 || blocks[0].Y != 20 || blocks[0].Width != 95 || blocks[0].Height != 18 {
		t.Fatalf("line 0 mismatch: %+v", blocks[0])
	}
	if blocks[1].Text != "Passed" || blocks[1].Y != 50 {
		t.Fatalf("line 1 mismatch: %+v", blocks[1])
	}
}
