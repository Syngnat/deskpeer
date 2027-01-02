package agentcli

import (
	"fmt"
	"testing"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestSanitizeConversationTitleUnicodeByteOffsetSelfClosingAndMidSentence(t *testing.T) {
	convUUID := "8517c957-b36b-401c-bdfd-e98be7f9caf9"

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			// 'İ' (U+0130) is 2 UTF-8 bytes, while strings.ToLower("İ") expands to
			// 3 UTF-8 bytes ("i\u0307"). Old strings.ToLower byte-offset slicing
			// panicked with slice bounds out of range here!
			name: "turkish_dotted_I_trailing_noise_no_panic",
			raw:  "İİİİİİİİ <environment_context>hidden noise</environment_context>",
			want: "İİİİİİİİ",
		},
		{
			name: "turkish_dotted_I_prefix_and_suffix_around_noise",
			raw:  "İİİ <environment_context>noise</environment_context> Fix İstanbul parser",
			want: "İİİ Fix İstanbul parser",
		},
		{
			name: "turkish_dotted_I_before_user_request",
			raw:  "İİİ <USER_REQUEST>\nFix İstanbul bug\n</USER_REQUEST>",
			want: "Fix İstanbul bug",
		},
		{
			// 'K' (U+212A, Kelvin sign) is 3 UTF-8 bytes, while strings.ToLower("K")
			// shrinks to 1 UTF-8 byte ("k"). Old byte-offset slicing corrupted UTF-8!
			name: "kelvin_sign_contraction_no_utf8_corruption",
			raw:  "KKK <SYSTEM_MESSAGE>boot info</SYSTEM_MESSAGE> Kelvin scale",
			want: "KKK Kelvin scale",
		},
		{
			name: "self_closing_noise_tag_strips_tag_only",
			raw:  "<environment_context/> Fix WebRTC reconnect",
			want: "Fix WebRTC reconnect",
		},
		{
			name: "self_closing_noise_tag_with_attrs_and_space",
			raw:  "Prefix <environment_context scope=\"host\" /> Suffix",
			want: "Prefix Suffix",
		},
		{
			name: "self_closing_user_request_does_not_wipe_title",
			raw:  "Fix <USER_REQUEST/> parser",
			want: "Fix parser",
		},
		{
			name: "mid_sentence_unclosed_noise_tag_must_not_truncate_tail",
			raw:  "Fix <environment_context> parser",
			want: "Fix <environment_context> parser",
		},
		{
			name: "mid_sentence_unclosed_noise_after_leading_closed_noise",
			raw:  "<SYSTEM_MESSAGE>boot</SYSTEM_MESSAGE>\nFix <environment_context> parser",
			want: "Fix <environment_context> parser",
		},
		{
			name: "leading_unclosed_noise_tag_is_truncated",
			raw:  "   <environment_context>unclosed leading metadata",
			want: "",
		},
		{
			name: "leading_closed_then_unclosed_noise_tag_is_truncated",
			raw:  "<SYSTEM_MESSAGE>boot</SYSTEM_MESSAGE>\n<environment_context>unclosed trailing noise",
			want: "",
		},
		{
			name: "case_insensitive_tag_with_spaces_in_close",
			raw:  "<EnViRoNmEnT_CoNtExT attr=\"x\">drop</environment_context >Keep me",
			want: "Keep me",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeConversationTitle(tc.raw, convUUID)
			if !utf8.ValidString(got) {
				t.Fatalf("SanitizeConversationTitle(%q) produced invalid UTF-8: %q", tc.raw, got)
			}
			if got != tc.want {
				t.Fatalf("SanitizeConversationTitle(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestHistoryBlocksBoundedGrowthUnderMassiveToolEviction(t *testing.T) {
	t.Run("huge_multi_step_turn_caps_blocks_and_preserves_invariants", func(t *testing.T) {
		cur := &protocol.AgentHistoryMessage{Role: "assistant"}
		const totalSteps = 400
		for i := 1; i <= totalSteps; i++ {
			appendAssistantThinking(cur, fmt.Sprintf("thought-%d", i), "\n\n")
			appendAssistantText(cur, fmt.Sprintf("step-%d", i), "\n\n")
			appendBoundedAssistantTool(cur, protocol.AgentHistoryToolItem{
				Name:    "shell",
				Summary: fmt.Sprintf("cmd-%d", i),
				Status:  "success",
			})
			if len(cur.Tools) > maxTranscriptToolsPerMsg {
				t.Fatalf("step %d: Tools grew past cap: %d > %d", i, len(cur.Tools), maxTranscriptToolsPerMsg)
			}
			if len(cur.Blocks) > maxTranscriptBlocksPerMsg {
				t.Fatalf("step %d: Blocks grew past cap: %d > %d", i, len(cur.Blocks), maxTranscriptBlocksPerMsg)
			}
		}
		finalizeAssistantHistoryBlocks(cur)
		if len(cur.Tools) != maxTranscriptToolsPerMsg || cur.TotalTools != totalSteps {
			t.Fatalf("Tools len=%d total=%d, want %d/%d", len(cur.Tools), cur.TotalTools, maxTranscriptToolsPerMsg, totalSteps)
		}
		if len(cur.Blocks) > maxTranscriptBlocksPerMsg {
			t.Fatalf("finalized Blocks len=%d > cap %d", len(cur.Blocks), maxTranscriptBlocksPerMsg)
		}
		assertValidHistoryBlocksInvariant(t, "massive-eviction", *cur)
	})

	t.Run("alternating_thinking_and_text_without_tools_stays_bounded", func(t *testing.T) {
		cur := &protocol.AgentHistoryMessage{Role: "assistant"}
		for i := 1; i <= 500; i++ {
			appendAssistantThinking(cur, fmt.Sprintf("t%d", i), "\n\n")
			appendAssistantText(cur, fmt.Sprintf("p%d", i), "\n\n")
			if len(cur.Blocks) > maxTranscriptBlocksPerMsg {
				t.Fatalf("iter %d: Blocks len=%d > cap %d", i, len(cur.Blocks), maxTranscriptBlocksPerMsg)
			}
		}
		finalizeAssistantHistoryBlocks(cur)
		assertValidHistoryBlocksInvariant(t, "alternating-no-tools", *cur)
		if len(cur.Blocks) > maxTranscriptBlocksPerMsg {
			t.Fatalf("finalized Blocks len=%d > cap %d", len(cur.Blocks), maxTranscriptBlocksPerMsg)
		}
	})
}
