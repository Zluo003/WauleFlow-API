package service

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	AudioModelSeedAudio15     = "seed-audio-1.5"
	AudioBillingModePerSecond = "per_second"

	AudioScenarioTextReading = "text-reading"
	AudioScenarioOmniDubbing = "omni-dubbing"

	SeedAudio15TextReadingMaxChars = 300
	SeedAudio15OmniDubbingMaxChars = 10000
	SeedAudio15MaxRefImages        = 1
	SeedAudio15MaxRefAudios        = 6
	SeedAudio15MaxRefVideos        = 1

	SeedAudio15DefaultNoVideoPrice   = 0.05
	SeedAudio15DefaultWithVideoPrice = 0.10
)

// AudioAdapterCatalogItem 描述 Admin 端可选音频上游适配器元数据。
type AudioAdapterCatalogItem struct {
	Type              string   `json:"type"`
	Modality          string   `json:"modality"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	DefaultBaseURL    string   `json:"default_base_url"`
	DefaultModels     []string `json:"default_models"`
	RecommendedModels []string `json:"recommended_models"`
}

// AudioAdminModelCatalogItem 描述 Admin 端展示的内置音频逻辑模型规格摘要。
type AudioAdminModelCatalogItem struct {
	ID                  string   `json:"id"`
	Label               string   `json:"label"`
	Modality            string   `json:"modality"`
	Family              string   `json:"family"`
	BillingMode         string   `json:"billing_mode"`
	Currency            string   `json:"currency"`
	Resolutions         []string `json:"resolutions"`
	Ratios              []string `json:"ratios"`
	Scenarios           []string `json:"scenarios"`
	SupportsVoiceDesign bool     `json:"supports_voice_design"`
	VoiceCount          int      `json:"voice_count"`
	MaxRefImages        int      `json:"max_ref_images"`
	MaxRefAudios        int      `json:"max_ref_audios"`
	MaxRefVideos        int      `json:"max_ref_videos"`
	PricingSummary      string   `json:"pricing_summary"`
	SupportedAdapters   []string `json:"supported_adapters"`
}

// BuiltinAudioModelSpec 描述内置标准音频逻辑模型的完整规格、约束、音色表与按秒分档定价。
type BuiltinAudioModelSpec struct {
	ID                  string
	Label               string
	Family              string
	Description         string
	BillingMode         string
	Currency            string
	Scenarios           []string
	DefaultScenario     string
	SupportsVoiceDesign bool
	TextReadingMaxChars int
	OmniDubbingMaxChars int
	MaxRefImages        int
	MaxRefAudios        int
	MaxRefVideos        int
	NoVideoPrice        float64
	WithVideoPrice      float64
	PricingSummary      string
	SupportedAdapters   []string
	Voices              []CatalogAudioVoice
}

var (
	// seedAudio15Voices 完整收录 Seed Audio 1.5 官方文档第五节全部 143 个可用音色（严禁删改 voice_id）。
	seedAudio15Voices = []CatalogAudioVoice{
		{Title: "动漫海绵", Voice: "6954271730848240136"},
		{Title: "天津小哥", Voice: "7023305056589976095"},
		{Title: "黛玉", Voice: "7203252693555483196"},
		{Title: "台湾男生", Voice: "7200262470802346557"},
		{Title: "懒小羊", Voice: "7236944067072889405"},
		{Title: "猴哥", Voice: "7236944659547689531"},
		{Title: "活泼女声", Voice: "7366933865698431515"},
		{Title: "开朗学长", Voice: "7382879228393427493"},
		{Title: "紫薇", Voice: "7281175385486660155"},
		{Title: "华妃", Voice: "7360900412167164470"},
		{Title: "妩媚女声", Voice: "7459778019725414962"},
		{Title: "活泼女孩", Voice: "7462472428438950452"},
		{Title: "生动解说", Voice: "7592679314714268186"},
		{Title: "精品有声书", Voice: "7592679474223649318"},
		{Title: "桃花庵主", Voice: "7595496872207192627", Gender: "男", Age: "中年", Language: "中文方言", Style: "情景演绎"},
		{Title: "猪猪侠", Voice: "7595864865109971499", Gender: "男", Age: "少年", Language: "普通话", Style: "知名 IP"},
		{Title: "灵动女声", Voice: "7595874585833116170", Gender: "女", Age: "青年", Language: "普通话", Style: "广告口播"},
		{Title: "苏感低音", Voice: "7595864590013960747", Gender: "男", Age: "中年", Language: "普通话", Style: "情景演绎"},
		{Title: "乌萨七", Voice: "7595864815097090566", Gender: "男", Age: "少年", Language: "普通话", Style: "知名 IP"},
		{Title: "唐僧", Voice: "7595864466315547142", Gender: "男", Age: "中年", Language: "普通话", Style: "知名 IP"},
		{Title: "厚实男声", Voice: "7595864918235025961", Gender: "男", Age: "中年", Language: "普通话", Style: "适合旁白"},
		{Title: "阳光美眉", Voice: "7595864529204941348", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "和蔼奶奶", Voice: "7595874438051009050", Gender: "女", Age: "老年", Language: "普通话", Style: "情景演绎"},
		{Title: "派星星", Voice: "7595861679376699931", Gender: "男", Age: "少年", Language: "普通话", Style: "知名 IP"},
		{Title: "佩奇猪", Voice: "7595861557599277618", Gender: "女", Age: "少年", Language: "普通话", Style: "知名 IP"},
		{Title: "萌娃百科", Voice: "7595860804197421594", Gender: "男", Age: "幼儿", Language: "普通话", Style: "适合旁白"},
		{Title: "磁性男主播", Voice: "7595862660667675178", Gender: "男", Age: "青年", Language: "中文方言", Style: "广告口播"},
		{Title: "清醒语录", Voice: "7595863083214443014", Gender: "女", Age: "青年", Language: "普通话", Style: "广告口播"},
		{Title: "甜美软妹", Voice: "7595864041617101353", Gender: "女", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "小八酱", Voice: "7595864734746808895", Gender: "男", Age: "少年", Language: "普通话", Style: "知名 IP"},
		{Title: "如来", Voice: "7595860952910664219", Gender: "男", Age: "中年", Language: "普通话", Style: "知名 IP"},
		{Title: "天津小哥", Voice: "7595861929160086062", Gender: "男", Age: "青年", Language: "中文方言", Style: "情景演绎"},
		{Title: "沉稳解说Pro", Voice: "7595864320450236969", Gender: "男", Age: "中年", Language: "普通话", Style: "适合旁白"},
		{Title: "文静学姐", Voice: "7595864392411910710", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "做作夹子音", Voice: "7595860655865860658", Gender: "女", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "暖心学姐", Voice: "7595863981525307945", Gender: "女", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "雄厚配音", Voice: "7595863434084749830", Gender: "男", Age: "中年", Language: "普通话", Style: "适合旁白"},
		{Title: "猴哥", Voice: "7595861617552658970", Gender: "男", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "端庄女声", Voice: "7595863846460330550", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "开朗学长", Voice: "7595864247540650539", Gender: "男", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "熊爸爸讲故事", Voice: "7595862889072693802", Gender: "男", Age: "中年", Language: "普通话", Style: "适合旁白"},
		{Title: "皇上", Voice: "7595861870636962350", Gender: "男", Age: "中年", Language: "普通话", Style: "知名 IP"},
		{Title: "奶萌男宝", Voice: "7595863496596656659", Gender: "男", Age: "少年", Language: "普通话", Style: "情景演绎"},
		{Title: "调皮公主", Voice: "7595864107316679222", Gender: "女", Age: "少年", Language: "普通话", Style: "情景演绎"},
		{Title: "温柔女声", Voice: "7595874500562915867", Gender: "女", Age: "青年", Language: "普通话", Style: "广告口播"},
		{Title: "流畅女声", Voice: "7595863207604916772", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "活泼女孩", Voice: "7595874379712434715", Gender: "女", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "春日部姐姐", Voice: "7595860875005661747", Gender: "女", Age: "青年", Language: "中文方言", Style: "情景演绎"},
		{Title: "台湾腔甜妹", Voice: "7595862579407229467", Gender: "女", Age: "青年", Language: "中文方言", Style: "情景演绎"},
		{Title: "知性熟女", Voice: "7595863924013011498", Gender: "女", Age: "中年", Language: "普通话", Style: "广告口播"},
		{Title: "超萌小奶音", Voice: "7595863683868135999", Gender: "女", Age: "幼儿", Language: "普通话", Style: "情景演绎"},
		{Title: "华妃", Voice: "7595859597395497523", Gender: "女", Age: "青年", Language: "普通话", Style: "知名 IP"},
		{Title: "正义勇士", Voice: "7595859507083743771", Gender: "男", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "真人播客男", Voice: "7595863320662381099", Gender: "男", Age: "少年", Language: "中文方言", Style: "情景演绎"},
		{Title: "儿童绘本", Voice: "7595862828058153514", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "活泼女声", Voice: "7595863379848204806", Gender: "女", Age: "青年", Language: "普通话", Style: "广告口播"},
		{Title: "搞怪鸭子嗓", Voice: "7595864981745177142", Gender: "男", Age: "少年", Language: "普通话", Style: "情景演绎"},
		{Title: "少女心事", Voice: "7595864679474270774", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "软萌童声", Voice: "7595863749165060649", Gender: "女", Age: "幼儿", Language: "普通话", Style: "情景演绎"},
		{Title: "真人播客女", Voice: "7595863017200292406"},
		{Title: "慵懒男声", Voice: "7595865041291711018", Gender: "男", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "黛玉", Voice: "7595861737924989478", Gender: "女", Age: "青年", Language: "普通话", Style: "知名 IP"},
		{Title: "神厨老佛爷", Voice: "7595859998249325102", Gender: "女", Age: "中年", Language: "普通话", Style: "知名 IP"},
		{Title: "蜡笔小妮", Voice: "7595860372582568486", Gender: "女", Age: "少年", Language: "中文方言", Style: "知名 IP"},
		{Title: "九小月", Voice: "7595861420424565257", Gender: "女", Age: "青年", Language: "普通话", Style: "情景演绎"},
		{Title: "懒小羊", Voice: "7595861498145018394", Gender: "男", Age: "少年", Language: "普通话", Style: "知名 IP"},
		{Title: "情感语录", Voice: "7595860717295637001", Gender: "女", Age: "青年", Language: "普通话", Style: "适合旁白"},
		{Title: "台湾男生", Voice: "7595861814085161523", Gender: "男", Age: "青年", Language: "中文方言", Style: "情景演绎"},
		{Title: "娇弱女", Voice: "7596773300513018395", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "温柔软妹", Voice: "7597330727050416666", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "含蓄女声", Voice: "7597330555054592521", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "TVB女声Pro", Voice: "7597329815800123954", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "低沉大叔", Voice: "7597329680416379419", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "憨萌福娃", Voice: "7597330126698713609", Gender: "男", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "聪慧胖仔", Voice: "7597330240997691950", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "爽快小哥", Voice: "7597329730446037550", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "飒爽少侠", Voice: "7597329616751039026", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "明媚女声", Voice: "7597330622431892014", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "孤傲公子", Voice: "7597005810589241865", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "猴哥", Voice: "7597330443867787822", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "冷酷女生", Voice: "7597006330401919515", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "温婉女生", Voice: "7597005988335456818", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "狐媚姐姐", Voice: "7597329385917518345", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "皇上", Voice: "7597006062675300874", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "优雅女声", Voice: "7597329485985223214", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "纯净女声", Voice: "7597329938055696906", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "成熟御姐", Voice: "7597329155633451558", Gender: "女", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "老实小哥", Voice: "7597005874686595594", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "暖心哥哥", Voice: "7597005607765283378", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "阳光小男孩", Voice: "7597330049687097866", Gender: "男", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "将门女将", Voice: "7597329213435154971", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "邻居阿姨", Voice: "7597004797014708745", Gender: "女", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "成熟总裁", Voice: "7597006244389327411", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "稳重男声", Voice: "7597005026761904690", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "开朗男大", Voice: "7597005676115661321", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "八戒Pro", Voice: "7597330350674547251", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "清润女声", Voice: "7597004927570809390", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "低音炮", Voice: "7597329882745410057", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "甜软萌妹", Voice: "7597005101122720306", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "正气女声", Voice: "7597009953852756490", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "气质阿姨", Voice: "7597006172771586569", Gender: "女", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "清甜女声", Voice: "7597004609592234522", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "深夜博客", Voice: "7597328904042320394", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "蜡笔小新", Voice: "7597330401786335790", Gender: "男", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "严厉大叔", Voice: "7597004543045407241", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "紫薇", Voice: "7597330495910711854", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "豪放男子", Voice: "7597004865990038067", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "黛玉", Voice: "7597330678136443418", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "傲娇霸总", Voice: "7597005746466722330", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "英气飒姐", Voice: "7597328708042494473", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "随性男声", Voice: "7597003746723238426", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "糯音女孩", Voice: "7597330191790117427", Gender: "女", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "清冷女主", Voice: "7597006397452063270", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "冷酷哥哥", Voice: "7597004070573838875", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "妩媚熟女", Voice: "7597328596478202419", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "权威精英男", Voice: "7597329550942409254", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "严肃大叔", Voice: "7597004144729133614", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "呆萌小男孩", Voice: "7597329321715307035", Gender: "男", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "威严老爷子", Voice: "7597328986699469338", Gender: "男", Age: "老年", Language: "普通话", Style: "多情感"},
		{Title: "软糯少女音", Voice: "7597005358120309275", Gender: "女", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "妩媚女声", Voice: "7597005254638440987", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "磁性嗓音", Voice: "7597004217466753545", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "温和女声", Voice: "7597004476456636938", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "硬朗大爷", Voice: "7597003695544341019", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "霸气帝王", Voice: "7597003643388170762", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "慈祥奶奶", Voice: "7597328834844693001", Gender: "女", Age: "老年", Language: "普通话", Style: "多情感"},
		{Title: "清亮男声Pro", Voice: "7597005173025673755", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "乖巧男孩", Voice: "7597004393837236774", Gender: "男", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "乖巧萌妹", Voice: "7597003375837712942", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "爽朗学长", Voice: "7597004281639604774", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "亲切伯伯", Voice: "7597004714751824422", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "正直哥哥", Voice: "7597002981493445170", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "动漫海绵", Voice: "7597330306718241290", Gender: "男", Age: "少年", Language: "普通话", Style: "多情感"},
		{Title: "沉稳大叔", Voice: "7597003587289354761", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "直爽女大", Voice: "7597003459665072686", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "逗趣男声", Voice: "7597002881593512458", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "慈祥爷爷", Voice: "7597005479771902515", Gender: "男", Age: "老年", Language: "普通话", Style: "多情感"},
		{Title: "温柔叔叔", Voice: "7597005419134849587", Gender: "男", Age: "中年", Language: "普通话", Style: "多情感"},
		{Title: "优柔公子", Voice: "7597003296930271790", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "自信男声", Voice: "7597003523200389670", Gender: "男", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "灵动甜妹", Voice: "7597329046812234250", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "奶萌少女", Voice: "7597004340745736750", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
		{Title: "天真妹妹", Voice: "7597003244434362926", Gender: "女", Age: "青年", Language: "普通话", Style: "多情感"},
	}

	seedAudio15VoiceMap = func() map[string]CatalogAudioVoice {
		m := make(map[string]CatalogAudioVoice, len(seedAudio15Voices))
		for _, v := range seedAudio15Voices {
			m[v.Voice] = v
		}
		return m
	}()

	builtinAudioAdapters = []AudioAdapterCatalogItem{
		{
			Type:              VideoAdapterMaiToken,
			Modality:          MediaModalityAudio,
			Name:              "MaiToken（Seed Audio 官方配音协议）",
			Description:       "MaiToken 官方 Seed Audio 1.5 异步语音生成与多模态配音协议（/v1/audio/generations），支持文本朗读、音色设计与视频/音频/图片多模态配音，按实际输出整秒结算",
			DefaultBaseURL:    "https://api.mai-token.com",
			DefaultModels:     []string{AudioModelSeedAudio15},
			RecommendedModels: []string{AudioModelSeedAudio15},
		},
	}

	builtinAudioModelSpecs = []BuiltinAudioModelSpec{
		{
			ID:                  AudioModelSeedAudio15,
			Label:               "Seed Audio 1.5",
			Family:              "seed-audio",
			Description:         "高自然度语音生成与多模态配音模型，支持文本朗读（text-reading）、音色设计与多模态配音（omni-dubbing），内置 143 个官方音色，按实际输出整秒精准结算",
			BillingMode:         AudioBillingModePerSecond,
			Currency:            "CNY",
			Scenarios:           []string{AudioScenarioTextReading, AudioScenarioOmniDubbing},
			DefaultScenario:     AudioScenarioOmniDubbing,
			SupportsVoiceDesign: true,
			TextReadingMaxChars: SeedAudio15TextReadingMaxChars,
			OmniDubbingMaxChars: SeedAudio15OmniDubbingMaxChars,
			MaxRefImages:        SeedAudio15MaxRefImages,
			MaxRefAudios:        SeedAudio15MaxRefAudios,
			MaxRefVideos:        SeedAudio15MaxRefVideos,
			NoVideoPrice:        SeedAudio15DefaultNoVideoPrice,
			WithVideoPrice:      SeedAudio15DefaultWithVideoPrice,
			PricingSummary:      fmt.Sprintf("无参考视频: ¥%.2f/秒 · 含参考视频: ¥%.2f/秒", SeedAudio15DefaultNoVideoPrice, SeedAudio15DefaultWithVideoPrice),
			SupportedAdapters:   []string{VideoAdapterMaiToken},
			Voices:              seedAudio15Voices,
		},
	}

	builtinAudioModelMap = func() map[string]BuiltinAudioModelSpec {
		m := make(map[string]BuiltinAudioModelSpec, len(builtinAudioModelSpecs))
		for _, spec := range builtinAudioModelSpecs {
			m[spec.ID] = spec
		}
		return m
	}()

	builtinAudioAdapterMap = func() map[string]AudioAdapterCatalogItem {
		m := make(map[string]AudioAdapterCatalogItem, len(builtinAudioAdapters))
		for _, item := range builtinAudioAdapters {
			m[item.Type] = item
		}
		return m
	}()
)

// ListSeedAudio15Voices 返回全部 143 个 Seed Audio 1.5 官方音色副本。
func ListSeedAudio15Voices() []CatalogAudioVoice {
	out := make([]CatalogAudioVoice, len(seedAudio15Voices))
	copy(out, seedAudio15Voices)
	return out
}

// IsValidSeedAudio15VoiceID 判断 voice_id 是否在 Seed Audio 1.5 官方 143 音色表中。
func IsValidSeedAudio15VoiceID(voiceID string) bool {
	_, ok := seedAudio15VoiceMap[strings.TrimSpace(voiceID)]
	return ok
}

// ListBuiltinAudioModelSpecs 返回全部内置音频模型规格副本。
func ListBuiltinAudioModelSpecs() []BuiltinAudioModelSpec {
	out := make([]BuiltinAudioModelSpec, len(builtinAudioModelSpecs))
	copy(out, builtinAudioModelSpecs)
	return out
}

// GetBuiltinAudioModelSpec 按逻辑模型 ID 或别名查找内置音频模型规格（忽略大小写）。
func GetBuiltinAudioModelSpec(modelID string) (BuiltinAudioModelSpec, bool) {
	normalized := strings.ToLower(strings.TrimSpace(modelID))
	switch normalized {
	case "seed-audio-1-5", "seed_audio_1_5", "doubao-seed-audio-1.5", "doubao-seed-audio-1-5":
		normalized = AudioModelSeedAudio15
	}
	spec, ok := builtinAudioModelMap[normalized]
	return spec, ok
}

// IsBuiltinAudioModel 判断逻辑模型 ID 是否属于内置音频模型目录。
func IsBuiltinAudioModel(modelID string) bool {
	_, ok := GetBuiltinAudioModelSpec(modelID)
	return ok
}

// GetAudioAdapterCatalogItem 按适配器类型返回音频适配器元数据。
func GetAudioAdapterCatalogItem(adapterType string) (AudioAdapterCatalogItem, bool) {
	item, ok := builtinAudioAdapterMap[strings.ToLower(strings.TrimSpace(adapterType))]
	return item, ok
}

// GetAudioAdminCatalogItems 返回 Admin 端音频适配器与模型列表。
func GetAudioAdminCatalogItems() ([]AudioAdapterCatalogItem, []AudioAdminModelCatalogItem) {
	adapters := make([]AudioAdapterCatalogItem, len(builtinAudioAdapters))
	copy(adapters, builtinAudioAdapters)

	models := make([]AudioAdminModelCatalogItem, 0, len(builtinAudioModelSpecs))
	for _, spec := range builtinAudioModelSpecs {
		models = append(models, AudioAdminModelCatalogItem{
			ID:                  spec.ID,
			Label:               spec.Label,
			Modality:            MediaModalityAudio,
			Family:              spec.Family,
			BillingMode:         spec.BillingMode,
			Currency:            spec.Currency,
			Resolutions:         []string{},
			Ratios:              []string{},
			Scenarios:           copyVideoStrings(spec.Scenarios),
			SupportsVoiceDesign: spec.SupportsVoiceDesign,
			VoiceCount:          len(spec.Voices),
			MaxRefImages:        spec.MaxRefImages,
			MaxRefAudios:        spec.MaxRefAudios,
			MaxRefVideos:        spec.MaxRefVideos,
			PricingSummary:      spec.PricingSummary,
			SupportedAdapters:   copyVideoStrings(spec.SupportedAdapters),
		})
	}
	return adapters, models
}

// BuildCatalogMediaModel 将内置音频模型规格转换为脱敏下游 CatalogMediaModel（含场景约束与全部 143 官方音色）。
func (spec BuiltinAudioModelSpec) BuildCatalogMediaModel() CatalogMediaModel {
	voices := make([]any, 0, len(spec.Voices))
	for _, v := range spec.Voices {
		voices = append(voices, v)
	}
	mode := make([]any, 0, len(spec.Scenarios))
	for _, sc := range spec.Scenarios {
		mode = append(mode, sc)
	}
	limits := map[string]CatalogAudioScenarioLimit{
		AudioScenarioTextReading: {
			MaxPromptLength:              spec.TextReadingMaxChars,
			VoiceRequired:                true,
			MaxImages:                    0,
			MaxAudios:                    0,
			MaxVideos:                    0,
			ImageExclusiveWithAudioVideo: false,
		},
		AudioScenarioOmniDubbing: {
			MaxPromptLength:              spec.OmniDubbingMaxChars,
			VoiceRequired:                false,
			MaxImages:                    spec.MaxRefImages,
			MaxAudios:                    spec.MaxRefAudios,
			MaxVideos:                    spec.MaxRefVideos,
			ImageExclusiveWithAudioVideo: true,
		},
	}

	return CatalogMediaModel{
		ID:                  spec.ID,
		Label:               spec.Label,
		Modality:            MediaModalityAudio,
		SupportsPrice:       true,
		Mode:                mode,
		Voices:              voices,
		Scenarios:           copyVideoStrings(spec.Scenarios),
		SupportsVoiceDesign: spec.SupportsVoiceDesign,
		ScenarioLimits:      limits,
		Description:         spec.Description,
		PricingSummary:      spec.PricingSummary,
	}
}

// EstimateAudioDurationSeconds 按场景、提示词字数与参考视频时长预估输出音频秒数（用于实时询价与预冻结）。
func EstimateAudioDurationSeconds(scenario string, promptChars int, hasRefVideo bool, inputVideoDurations []float64) int {
	sc := strings.ToLower(strings.TrimSpace(scenario))
	if hasRefVideo {
		maxVideoDur := 0.0
		for _, d := range inputVideoDurations {
			if d > maxVideoDur && !math.IsNaN(d) && !math.IsInf(d, 0) {
				maxVideoDur = d
			}
		}
		if maxVideoDur > 0 {
			sec := int(math.Ceil(maxVideoDur))
			if sec < 3 {
				sec = 3
			}
			if sec > 600 {
				sec = 600
			}
			return sec
		}
	}

	if promptChars <= 0 {
		return 5
	}
	est := int(math.Ceil(float64(promptChars) / 4.0))
	if sc == AudioScenarioTextReading {
		if est < 3 {
			est = 3
		}
		if est > 90 {
			est = 90
		}
		return est
	}
	if est < 5 {
		est = 5
	}
	if est > 180 {
		est = 180
	}
	return est
}

// ResolveAudioBillingSeconds 按官方规则确定最终结算整秒数：
// 优先 usage.billing_seconds -> usage.duration_seconds(seconds) -> ceil(usage.output_audio_duration) -> ceil(outputDuration) -> fallback，至少 1 秒。
func ResolveAudioBillingSeconds(outputDuration float64, usage *MediaTaskUsage, fallbackSeconds int) int {
	if usage != nil {
		if usage.BillingSeconds > 0 {
			return usage.BillingSeconds
		}
		if usage.DurationSeconds > 0 {
			return usage.DurationSeconds
		}
		if usage.OutputAudioDuration > 0 && !math.IsNaN(usage.OutputAudioDuration) && !math.IsInf(usage.OutputAudioDuration, 0) {
			sec := int(math.Ceil(usage.OutputAudioDuration))
			if sec < 1 {
				sec = 1
			}
			return sec
		}
	}
	if outputDuration > 0 && !math.IsNaN(outputDuration) && !math.IsInf(outputDuration, 0) {
		sec := int(math.Ceil(outputDuration))
		if sec < 1 {
			sec = 1
		}
		return sec
	}
	if fallbackSeconds > 0 {
		return fallbackSeconds
	}
	return 1
}

// resolveAudioTierPrices 解析账号 pricing_override 与模型基准价，返回 (noVideoPrice, withVideoPrice)。
func resolveAudioTierPrices(spec BuiltinAudioModelSpec, pricingOverride map[string]any) (float64, float64) {
	noVideo := spec.NoVideoPrice
	withVideo := spec.WithVideoPrice
	if len(pricingOverride) == 0 {
		return noVideo, withVideo
	}
	candidates := []map[string]any{pricingOverride}
	if sub, ok := pricingOverride[spec.ID].(map[string]any); ok {
		candidates = append([]map[string]any{sub}, candidates...)
	}
	for _, m := range candidates {
		if v, ok := toFloat64(m["no_video"]); ok && v >= 0 {
			noVideo = v
		} else if v, ok := toFloat64(m["without_video_ref"]); ok && v >= 0 {
			noVideo = v
		}
		if v, ok := toFloat64(m["with_video"]); ok && v >= 0 {
			withVideo = v
		} else if v, ok := toFloat64(m["with_video_ref"]); ok && v >= 0 {
			withVideo = v
		}
		if len(candidates) > 1 {
			break
		}
	}
	return noVideo, withVideo
}

// CalculateBuiltinAudioQuote 计算内置音频模型的预估费用与预冻结额度。
func CalculateBuiltinAudioQuote(
	spec BuiltinAudioModelSpec,
	scenario string,
	promptChars int,
	hasRefVideo bool,
	inputVideoDurations []float64,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (*MediaQuoteResponse, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	noVideoPrice, withVideoPrice := resolveAudioTierPrices(spec, pricingOverride)
	unitPrice := noVideoPrice * rateMultiplier
	tierLabel := "无参考视频"
	if hasRefVideo {
		unitPrice = withVideoPrice * rateMultiplier
		tierLabel = "含参考视频"
	}
	estSeconds := EstimateAudioDurationSeconds(scenario, promptChars, hasRefVideo, inputVideoDurations)
	estimated := QuantizeUsageBillingAmount(float64(estSeconds) * unitPrice)
	rule := fmt.Sprintf("按秒计费（%s）：预估 %d 秒 × ¥%.2f/秒（完成后按实际输出整秒多退少补）", tierLabel, estSeconds, unitPrice)

	usage := MediaTaskUsage{
		BillingMode:     spec.BillingMode,
		DurationSeconds: estSeconds,
		BillingSeconds:  estSeconds,
		AudioCount:      1,
		Currency:        spec.Currency,
	}
	return &MediaQuoteResponse{
		Currency:      spec.Currency,
		EstimatedCost: estimated,
		HoldAmount:    estimated,
		PricingRule:   rule,
	}, usage
}

// CalculateBuiltinAudioActualCost 任务完成后按实际输出音频向上取整整秒精准核算实付费用（多退少补）。
func CalculateBuiltinAudioActualCost(
	spec BuiltinAudioModelSpec,
	hasRefVideo bool,
	outputDuration float64,
	upstreamUsage *MediaTaskUsage,
	fallbackSeconds int,
	rateMultiplier float64,
	pricingOverride map[string]any,
) (float64, MediaTaskUsage) {
	if rateMultiplier <= 0 {
		rateMultiplier = 1.0
	}
	noVideoPrice, withVideoPrice := resolveAudioTierPrices(spec, pricingOverride)
	unitPrice := noVideoPrice * rateMultiplier
	if hasRefVideo {
		unitPrice = withVideoPrice * rateMultiplier
	}
	billingSec := ResolveAudioBillingSeconds(outputDuration, upstreamUsage, fallbackSeconds)
	rawOutputDur := outputDuration
	audioCount := 1
	if upstreamUsage != nil {
		if upstreamUsage.OutputAudioDuration > 0 {
			rawOutputDur = upstreamUsage.OutputAudioDuration
		}
		if upstreamUsage.AudioCount > 0 {
			audioCount = upstreamUsage.AudioCount
		}
	}
	actual := QuantizeUsageBillingAmount(float64(billingSec) * unitPrice)
	return actual, MediaTaskUsage{
		BillingMode:         spec.BillingMode,
		DurationSeconds:     billingSec,
		OutputAudioDuration: math.Round(rawOutputDur*100) / 100,
		BillingSeconds:      billingSec,
		AudioCount:          audioCount,
		Currency:            spec.Currency,
	}
}

// AggregateActiveAudioCatalogModels 根据活跃可调度音频账号列表，动态聚合对外脱敏的 AudioModels。
func AggregateActiveAudioCatalogModels(accounts []MediaAccountRecord) []CatalogMediaModel {
	if len(accounts) == 0 {
		return []CatalogMediaModel{}
	}
	activeModels := make(map[string]struct{})
	customOrder := make([]string, 0)

	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		for _, binding := range acc.SupportedModels {
			if !binding.Enabled {
				continue
			}
			logical := strings.ToLower(strings.TrimSpace(binding.LogicalModel))
			if logical == "" {
				continue
			}
			spec, isBuiltin := GetBuiltinAudioModelSpec(logical)
			key := logical
			if isBuiltin {
				key = spec.ID
			}
			if _, exists := activeModels[key]; !exists {
				activeModels[key] = struct{}{}
				if !isBuiltin {
					customOrder = append(customOrder, logical)
				}
			}
		}
	}

	out := make([]CatalogMediaModel, 0, len(activeModels))
	for _, spec := range builtinAudioModelSpecs {
		if _, ok := activeModels[spec.ID]; !ok {
			continue
		}
		out = append(out, spec.BuildCatalogMediaModel())
	}

	sort.Strings(customOrder)
	for _, logical := range customOrder {
		out = append(out, CatalogMediaModel{
			ID:            logical,
			Label:         lookupFriendlyModelLabel(logical),
			Modality:      MediaModalityAudio,
			SupportsPrice: true,
		})
	}
	return out
}
