package midjourney

import (
	"errors"
	"strings"
	"testing"
)

func TestSanitizePrompt_StripsAllMidjourneyFlagsAndDashVariants(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "普通中英文提示词保留单连字符",
			raw:  "a sci-fi well-known cyberpunk cat in rain, 3d-render",
			want: "a sci-fi well-known cyberpunk cat in rain, 3d-render",
		},
		{
			name: "剥离基础版本与质量速度开关",
			raw:  "ancient temple in mist --v 6.1 --hd --fast --relax --turbo --draft --sd --raw --thinking --tile --stealth --public --video",
			want: "ancient temple in mist",
		},
		{
			name: "剥离全套数值与比例参数",
			raw:  "neon samurai --ar 16:9 --aspect 4:3 --c 50 --chaos 80 --s 750 --stylize 300 --w 500 --weird 200 --q 2 --quality 0.5 --r 4 --repeat 2 --iw 1.5 --sw 100 --ow 80 --cw 50 --seed 123456 --stop 80 --exp 25 --version 7 --niji 6",
			want: "neon samurai",
		},
		{
			name: "剥离多值引用与负向提示词参数",
			raw:  "futuristic portrait --sref https://img.example.com/1.png https://img.example.com/2.png --oref https://img.example.com/obj.jpg --cref https://img.example.com/char.png --no text, watermark, blurry hands --style raw --p abc1234 --profile myprof99",
			want: "futuristic portrait",
		},
		{
			name: "全角中文破折号归一化并剥离",
			raw:  "月光下的白鹤 —ar 9:16 ——v 6.1 –chaos 40 —fast —hd ——stylize 600 —no 模糊 文字 －－seed 42",
			want: "月光下的白鹤",
		},
		{
			name: "粘连在词尾的参数和紧凑数字写法",
			raw:  "赛博猫--v9 霓虹街道—ar 16:9 --c50 --s250 --ar=3:2 --style=raw --hd=true",
			want: "赛博猫 霓虹街道",
		},
		{
			name: "破折号与参数名之间带空格防绕过",
			raw:  "forest cabin — v 6 — ar 16:9 -- fast",
			want: "forest cabin",
		},
		{
			name: "布尔参数在句首或句中不误删后续正常描述",
			raw:  "--fast a cute golden retriever --hd running on --tile sunny beach --raw",
			want: "a cute golden retriever running on sunny beach",
		},
		{
			name: "句首无参--p与末尾带参--p区分处理",
			raw:  "--p a cute cat sitting on sofa --p myprofile",
			want: "a cute cat sitting on sofa",
		},
		{
			name: "未知双横线参数及其数值一并剥离",
			raw:  "mountain lake --future_flag 123 --unknown_switch --mystery_ratio 2:1 at dawn",
			want: "mountain lake at dawn",
		},
		{
			name: "纯参数无主体清洗后为空",
			raw:  "--v 6 --ar 16:9 --hd --no text",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizePrompt(tc.raw)
			if got != tc.want {
				t.Fatalf("SanitizePrompt(%q) = %q, want %q", tc.raw, got, tc.want)
			}
			// 再次校验输出中不含任何 --flag 残留。
			if strings.Contains(got, "--") {
				t.Fatalf("SanitizePrompt(%q) 仍残留双横线: %q", tc.raw, got)
			}
		})
	}
}

func TestBuildImaginePrompt(t *testing.T) {
	t.Run("带多张参考图与显式画幅", func(t *testing.T) {
		got, err := BuildImaginePrompt(
			"a cinematic lighthouse —v 6 --hd --fast --ar 1:1 --chaos 30",
			"16:9",
			[]string{"https://oss.example.com/ref1.png?sig=abc", "https://oss.example.com/ref2.jpg"},
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := "https://oss.example.com/ref1.png?sig=abc https://oss.example.com/ref2.jpg a cinematic lighthouse --ar 16:9 --v 9"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("画幅为空或auto时不拼--ar且固定--v 9", func(t *testing.T) {
		for _, ar := range []string{"", "   ", "auto", "AUTO"} {
			got, err := BuildImaginePrompt("minimalist ceramic vase --relax", ar, nil)
			if err != nil {
				t.Fatalf("ar=%q unexpected err: %v", ar, err)
			}
			want := "minimalist ceramic vase --v 9"
			if got != want {
				t.Fatalf("ar=%q got %q, want %q", ar, got, want)
			}
		}
	})

	t.Run("画幅参数注入非法flag被拒绝", func(t *testing.T) {
		_, err := BuildImaginePrompt("sunset", "16:9 --hd", nil)
		if !errors.Is(err, ErrInvalidPrompt) {
			t.Fatalf("want ErrInvalidPrompt, got %v", err)
		}
	})

	t.Run("非法参考图协议被拒绝", func(t *testing.T) {
		_, err := BuildImaginePrompt("sunset", "1:1", []string{"file:///etc/passwd"})
		if !errors.Is(err, ErrInvalidPrompt) {
			t.Fatalf("want ErrInvalidPrompt, got %v", err)
		}
	})

	t.Run("清洗后空提示词被拒绝", func(t *testing.T) {
		_, err := BuildImaginePrompt("—v 9 --hd --fast", "1:1", nil)
		if !errors.Is(err, ErrInvalidPrompt) {
			t.Fatalf("want ErrInvalidPrompt, got %v", err)
		}
	})
}
