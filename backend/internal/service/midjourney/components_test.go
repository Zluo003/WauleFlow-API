package midjourney

import "testing"

func TestExtractGridUButtons(t *testing.T) {
	rows := []discordActionRow{
		{
			Type: componentTypeActionRow,
			Components: []discordComponent{
				{Type: componentTypeButton, Style: 2, Label: "U1", CustomID: "MJ::JOB::upsample::1::job-uuid-1"},
				{Type: componentTypeButton, Style: 2, Label: "U2", CustomID: "MJ::JOB::upsample::2::job-uuid-1"},
				{Type: componentTypeButton, Style: 2, Label: "U3", CustomID: "MJ::JOB::upsample::3::job-uuid-1"},
				{Type: componentTypeButton, Style: 2, Label: "U4", CustomID: "MJ::JOB::upsample::4::job-uuid-1"},
				{Type: componentTypeButton, Style: 2, Label: "🔄", CustomID: "MJ::JOB::reroll::0::job-uuid-1::SOLO"},
			},
		},
		{
			Type: componentTypeActionRow,
			Components: []discordComponent{
				{Type: componentTypeButton, Style: 2, Label: "V1", CustomID: "MJ::JOB::variation::1::job-uuid-1"},
				{Type: componentTypeButton, Style: 2, Label: "V2", CustomID: "MJ::JOB::variation::2::job-uuid-1"},
				{Type: componentTypeButton, Style: 5, Label: "Web", URL: "https://midjourney.com/jobs/1"},
			},
		},
	}

	got := ExtractGridUButtons(rows)
	if len(got) != 4 {
		t.Fatalf("expected 4 U buttons, got %d: %#v", len(got), got)
	}
	if got[2] != "MJ::JOB::upsample::2::job-uuid-1" {
		t.Fatalf("unexpected U2 custom_id: %q", got[2])
	}
}

func TestFindUpscale4KButton(t *testing.T) {
	t.Run("标准 V9 单图优先命中 4K Subtle 而非 Creative 或 Vary/Pan/Zoom", func(t *testing.T) {
		rows := []discordActionRow{
			{
				Type: componentTypeActionRow,
				Components: []discordComponent{
					{Type: componentTypeButton, Style: 2, Label: "Upscale (4K Creative)", CustomID: "MJ::JOB::upsample_v9_4k_creative::1::job-1::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Upscale (4K Subtle)", CustomID: "MJ::JOB::upsample_v9_4k_subtle::1::job-1::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Vary (Subtle)", CustomID: "MJ::JOB::low_variation::1::job-1::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Vary (Strong)", CustomID: "MJ::JOB::high_variation::1::job-1::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Vary (Region)", CustomID: "MJ::Inpaint::1::job-1::SOLO"},
				},
			},
			{
				Type: componentTypeActionRow,
				Components: []discordComponent{
					{Type: componentTypeButton, Style: 2, Label: "Zoom Out 2x", CustomID: "MJ::Outpaint::50::1::job-1::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "⬅️", CustomID: "MJ::JOB::pan_left::1::job-1::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Animate", CustomID: "MJ::JOB::video::1::job-1::SOLO"},
				},
			},
		}

		cid, lbl, ok := FindUpscale4KButton(rows)
		if !ok {
			t.Fatalf("expected to find 4K upscale button")
		}
		if cid != "MJ::JOB::upsample_v9_4k_subtle::1::job-1::SOLO" {
			t.Fatalf("got custom_id=%q label=%q, want 4k_subtle", cid, lbl)
		}
	})

	t.Run("单 4K 按钮文案兼容 Upscale 4K 与纯 4K", func(t *testing.T) {
		rows := []discordActionRow{
			{
				Type: componentTypeActionRow,
				Components: []discordComponent{
					{Type: componentTypeButton, Style: 2, Label: "4K", CustomID: "MJ::JOB::v9_upscale_4k::1::job-2::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Vary (Strong)", CustomID: "MJ::JOB::high_variation::1::job-2::SOLO"},
				},
			},
		}
		cid, _, ok := FindUpscale4KButton(rows)
		if !ok || cid != "MJ::JOB::v9_upscale_4k::1::job-2::SOLO" {
			t.Fatalf("expected 4K button, got ok=%v cid=%q", ok, cid)
		}
	})

	t.Run("通用 Upscale (Subtle) 兼容回退", func(t *testing.T) {
		rows := []discordActionRow{
			{
				Type: componentTypeActionRow,
				Components: []discordComponent{
					{Type: componentTypeButton, Style: 2, Label: "Upscale (Subtle)", CustomID: "MJ::JOB::upsample_v6_2x_subtle::1::job-3::SOLO"},
					{Type: componentTypeButton, Style: 2, Label: "Upscale (Creative)", CustomID: "MJ::JOB::upsample_v6_2x_creative::1::job-3::SOLO"},
				},
			},
		}
		cid, _, ok := FindUpscale4KButton(rows)
		if !ok || cid != "MJ::JOB::upsample_v6_2x_subtle::1::job-3::SOLO" {
			t.Fatalf("expected Upscale (Subtle), got ok=%v cid=%q", ok, cid)
		}
	})

	t.Run("四宫格按钮与禁用按钮绝不被误判为 4K 放大按钮", func(t *testing.T) {
		rows := []discordActionRow{
			{
				Type: componentTypeActionRow,
				Components: []discordComponent{
					{Type: componentTypeButton, Style: 2, Label: "U1", CustomID: "MJ::JOB::upsample::1::job-4"},
					{Type: componentTypeButton, Style: 2, Label: "U2", CustomID: "MJ::JOB::upsample::2::job-4"},
					{Type: componentTypeButton, Style: 2, Label: "V1", CustomID: "MJ::JOB::variation::1::job-4"},
					{Type: componentTypeButton, Style: 2, Label: "Upscale (4K)", CustomID: "MJ::JOB::upsample_v9_4k::1::job-4", Disabled: true},
					{Type: componentTypeButton, Style: 2, Label: "Zoom Out 1.5x", CustomID: "MJ::Outpaint::75::1::job-4"},
					{Type: componentTypeButton, Style: 2, Label: "Pan Left", CustomID: "MJ::JOB::pan_left::1::job-4"},
				},
			},
		}
		cid, lbl, ok := FindUpscale4KButton(rows)
		if ok {
			t.Fatalf("should not match grid/disabled/zoom/pan buttons, got cid=%q label=%q", cid, lbl)
		}
	})
}

func TestProgressParsing(t *testing.T) {
	if pct, ok := ExtractProgressPercent("**cyber cat --v 9** - <@123> (31%) (fast)"); !ok || pct != 31 {
		t.Fatalf("got pct=%d ok=%v, want 31, true", pct, ok)
	}
	if !isWaitingOrProgressContent("**cyber cat --v 9** - <@123> (Waiting to start)") {
		t.Fatalf("expected Waiting to start to be detected as in-progress")
	}
	if isWaitingOrProgressContent("**cyber cat --v 9** - <@123> (fast)") {
		t.Fatalf("completed message without percent should not be treated as in-progress")
	}
}
