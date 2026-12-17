package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"unicode/utf8"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

var supportedLanguages = []string{
	textnorm.LangEN,
	textnorm.LangUR,
	textnorm.LangTR,
	textnorm.LangBN,
	textnorm.LangAR,
}

type langCorpus struct {
	displayFirst []string
	displayLast  []string
	bios         []string
	locations    []string
	influences   []string
	titleAdj     []string
	titleNoun    []string
	stanzas      []string
	rawTags      []string
	comments     []string
}

var corpora = map[string]langCorpus{
	textnorm.LangEN: {
		displayFirst: []string{
			"Clara", "Julian", "Eleanor", "Rowan", "Arthur", "Miriam", "Nathaniel", "Sylvia",
			"Theodore", "beatrice", "Gideon", "Iris", "Malcolm", "Nora", "Sebastian", "Vivian",
		},
		displayLast: []string{
			"Vane", "Whitaker", "Holloway", "Sterling", "Mercer", "Ashford", "Alden", "Keats",
			"thorne", "Finch", "Bramwell", "Larkin", "Hawthorne", "Sinclair",
		},
		bios: []string{
			"Writing lyric verse about harbor fog, old bookshops, and quiet hours.",
			"Poet exploring formal meter, blank verse, and coastal memory.",
			"Collecting notebooks of nocturnal ballads and architectural sketches.",
			"Student of English prosody, sonnets, and late-autumn light.",
			"Sharing short stanzas written on commuter trains and rainy mornings.",
			"Reader of Victorian elegies and contemporary ecological poetry.",
		},
		locations: []string{
			"London, UK", "Edinburgh, Scotland", "Boston, USA", "Dublin, Ireland",
			"Toronto, Canada", "Portland, USA", "Oxford, UK", "Melbourne, Australia",
		},
		influences: []string{
			"John Keats", "Emily Dickinson", "W.H. Auden", "Seamus Heaney",
			"Elizabeth Bishop", "Robert Frost", "Mary Oliver", "T.S. Eliot",
		},
		titleAdj: []string{
			"Silver", "Quiet", "Autumn", "Lantern", "Velvet", "Distant", "Amber", "Winter",
			"Fading", "Golden", "Hollow", "Midnight", "Tidal", "Crimson", "Broken", "Saffron",
		},
		titleNoun: []string{
			"Harbor", "Elegy", "Sonnet", "Courtyard", "Horizon", "Compass", "Meadow", "Bell",
			"Archive", "Shadow", "Window", "River", "Letter", "Orchard", "Echo", "Bridge",
		},
		stanzas: []string{
			"The lantern sways beside the quiet quay,\nWhere silver gulls descend upon the bay,\nAnd every tide recalls a distant day,\nBefore the evening fog dissolves the sea.",
			"Beneath the cedar boughs the shadows creep,\nWhile winter bells across the valley ring,\nOld promises inside the orchard sleep,\nAwaiting breath of some returning spring.",
			"I folded letters by the windowpane,\nAnd watched the amber streetlights blur in rain,\nNo clock could measure what the heart would keep,\nWhen midnight settles heavy, calm, and deep.",
			"Walk softly through the courtyard after noon,\nWhere ivy climbs the weathered limestone wall,\nThe fountain murmurs to a rising moon,\nAnd dry leaves gather as the breezes fall.",
			"Upon the bridge where iron girders rust,\nThe river carries fragments of the sky,\nWe trace our names inside the golden dust,\nAnd let the hurried century pass by.",
			"No single star remains above the hill,\nYet water remembers the shape of flame,\nEach syllable grows luminous and still,\nWhen spoken softly without pride or blame.",
			"Through open casements drifts the scent of pine,\nA notebook rests beside a cooling cup,\nThe ink still wet along a crooked line,\nUntil the eastern ridge begins to light up.",
			"Between the station arches pigeons wheel,\nAbove the cobbles damp with early dew,\nWhat steel forgets, the patient seasons heal,\nAnd morning paints the iron rafters blue.",
			"A compass needle trembles toward the north,\nWhile cargo ships depart the outer pier,\nWe send our fragile paper vessels forth,\nAnd listen for the songs we wish to hear.",
			"In quiet rooms where dusty volumes stand,\nA marginal note outlives the writer's hand,\nIts faded graphite whispers to the page,\nAcross the silence of another age.",
		},
		rawTags: []string{
			"sonnet", "lyric", "elegy", "freeverse", "autumn", "harbor", "midnight", "solitude",
			"nature", "memory", "ballad", "meter", "couplet", "englishpoetry", "lantern", "ocean",
			"rain", "twilight", "morning", "library", "ink", "stanza", "rhyme", "melancholy",
			"pastoral", "winter", "spring", "river", "stars", "letters", "echo", "reflection",
			"notebook", "classic", "modernverse", "ode", "villanelle", "imagery", "horizon", "dawn",
		},
		comments: []string{
			"The cadence in the opening stanza carries such a steady pulse.",
			"Loved the quiet imagery around the water and lantern light.",
			"That closing couplet lands with remarkable restraint.",
			"Wonderful rhythm here—reads effortlessly aloud.",
			"The shift from dusk to stillness feels very earned.",
			"Really struck by how clean the rhyme scheme feels without forcing syntax.",
		},
	},
	textnorm.LangUR: {
		displayFirst: []string{
			"احمد", "فاطمہ", "زید", "عائشہ", "بلال", "مریم", "حسان", "ثناء",
			"عمر", "حرا", "سعد", "نور", "طالب", "سدرہ", "کامران", "ماہین",
		},
		displayLast: []string{
			"فاروقی", "نقوی", "صدیقی", "قریشی", "کاظمی", "چشتی", "ملک", "خان",
			"شیرازی", "دہلوی", "لاہوری", "رضوی", "جعفری", "انصاری",
		},
		bios: []string{
			"غزل اور نظم کا طالب علم، کلاسیکی ردیف و قافیہ سے شغف۔",
			"شام کے سائے، بارش اور پرانے شہروں کی یاد میں اشعار۔",
			"اردو ادب، بحور اور جدید شاعری کا قاری اور لکھاری۔",
			"چائے کی پیالی اور رات کے سناٹے میں کہے گئے چند مصرعے۔",
			"دہلی و لاہور کی شعری روایت سے متاثر ایک مسافر۔",
			"لفظوں کے آئینے میں احساسات کو ترتیب دینے کی کوشش۔",
		},
		locations: []string{
			"لاہور، پاکستان", "کراچی، پاکستان", "دہلی، بھارت", "لکھنؤ، بھارت",
			"اسلام آباد، پاکستان", "حیدرآباد، دکن", "ملتان، پاکستان", "پشاور، پاکستان",
		},
		influences: []string{
			"مرزا غالب", "فیض احمد فیض", "علامہ اقبال", "پروین شاکر",
			"ناصر کاظمی", "احمد فراز", "جون ایلیا", "میر تقی میر",
		},
		titleAdj: []string{
			"خاموش", "چاندنی", "آوارہ", "پرانی", "سنہری", "دھندلی", "گمشدہ", "انجانی",
			"مُضْطَرِب", "اُداس", "نیلی", "آخری", "مہکتی", "سرد", "بےنام", "روشن",
		},
		titleNoun: []string{
			"شام", "غزل", "آئینہ", "ساحل", "دَرْیا", "بارش", "سفر", "خواب",
			"چراغ", "گلی", "صدا", "موسم", "پہلو", "کتاب", "آسمان", "یاد",
		},
		stanzas: []string{
			"شام کے سائے میں اب بھی چراغ جلتا ہے\nدلِ ناداں کسی امید پہ سنبھلتا ہے\nوقت کے دریا میں بہتے رہے سبھی موسم\nآئینہ دیکھ کے ہر عکس ہی بدلتا ہے",
			"بارشوں نے پھر سے آ کر دستک دی ہے دروازے پر\nیاد آیا کوئی چہرہ اسی پرانے اندازے پر\nرات بھر گونجتی رہیں خاموش ہواؤں کی صدائیں\nلکھ دیا نام تمہارا ہم نے کاغذ کے کنارے پر",
			"ستاروں کی بزم میں تنہا کھڑا ہوں میں\nاپنے ہی خیالوں کے صحرا میں گم ہوا ہوں میں\nکبھی جو لوٹ کے آؤ اس ویران گلی میں\nدیکھنا پتھر کی طرح اب بھی وہیں کھڑا ہوں میں",
			"لفظوں کا یہ قافلہ رکتا نہیں کہیں\nآنکھوں میں بسے خواب بکھرتے نہیں یہیں\nسفر کتنا ہی طویل ہو اے مسافرِ شب\nچلنے والوں کے قدم تھکتے نہیں کبھی",
			"دھندلی سی صبح میں پرندے لوٹ آئے ہیں\nشاخوں پہ نئے گیت ہواؤں نے گائے ہیں\nآئینہ دیکھ کر مسکرایا ہے موسمِ گل\nسبھی زخمِ پرانے اب بھلائے ہیں",
			"چاندنی رات میں سمندر کی لہر بولتی ہے\nخاموشی کے پردے میں کوئی بات کھلتی ہے\nجتنا بھی چھپائیں ہم اپنے دل کی کہانی کو\nہر ایک سطر میں تصویرِ یار ملتی ہے",
			"بے نام سی خواہش کا دیا بجھنے نہ پائے\nآنکھوں میں سجا خواب کہیں کھو نہ جائے\nہوا تیز سہی مگر حوصلہ بلند رکھنا\nساحل کے قریب آ کے سفینہ ڈوب نہ جائے",
			"پرانی کتابوں سے خوشبو سی آتی ہے\nگزرے ہوئے لمحوں کی صدا سناتی ہے\nقلم روک لوں تو بھی دل مانتا نہیں\nہر ایک غزل نیا درد جگاتی ہے",
			"خزاں کے پتوں نے زمین کو سجا دیا\nسرد ہوا نے پرانا قصہ سنا دیا\nجن راہوں پہ چلتے تھے ہم شام کے وقت\nانھی راستوں نے آج ہمیں بھلا دیا",
			"سحر کے اجالے میں جب آنکھ کھلتی ہے\nدل کو اک نئی تازگی سی ملتی ہے\nدُعاؤں کے سائے میں گزرتا ہے ہر دن\nمحبت کی شاخ پہ امید کھلتی ہے",
		},
		rawTags: []string{
			"غزل", "نظم", "شاعری", "اردو", "محبت", "شام", "بارش", "یادیں",
			"آئینہ", "سفر", "خواب", "چاندنی", "تنہائی", "درد", "امید", "ساحل",
			"خزاں", "بہار", "کتاب", "ستارے", "قافیہ", "ردیف", "مطلع", "مقطع",
			"لاہور", "دہلی", "اداس", "خاموشی", "چراغ", "ہوا", "دل", "سمندر",
			"صبح", "رات", "وفا", "الفاظ", "موسم", "زندگی", "آسمان", "دوستی",
		},
		comments: []string{
			"بہت خوبصورت ردیف اور قافیہ ہے، مطلع نے دل جیت لیا۔",
			"الفاظ کا انتخاب اور روانی قابلِ تعریف ہے۔",
			"اس شعر میں شام کا منظر بالکل آنکھوں کے سامنے آ گیا۔",
			"کمال کی سادگی اور گہرائی ہے اس کلام میں۔",
			"آخری مصرعہ بہت دیر تک یاد رہے گا، داد قبول کیجیے۔",
			"نہایت عمدہ بحر اور خوبصورت خیال پیش کیا ہے۔",
		},
	},
	textnorm.LangTR: {
		displayFirst: []string{
			"İbrahim", "Işık", "Özgür", "Çiğdem", "Şebnem", "Kağan", "Yağmur", "Deniz",
			"Emre", "Elif", "Kerem", "Gülşen", "Bora", "Aslı", "Cem", "Defne",
		},
		displayLast: []string{
			"Yılmaz", "Çelik", "Şahin", "Öztürk", "Aydın", "Güneş", "Kaya", "Demir",
			"Irmak", "Koç", "Arslan", "Taş", "Sönmez", "Aksoy",
		},
		bios: []string{
			"İstanbul sokaklarında hece ölçüsüyle şiirler yazan bir okur.",
			"Akşam rüzgârı, yağmur sesi ve eski defterlerden dizeler.",
			"Türkçe şiirin uyak ve redif geleneğini modern dizelerle buluşturan kalem.",
			"Boğaz kıyısında çay içerken düşen mısraların peşinde.",
			"Ilık sonbahar günlerinden ve unutulmuş istasyonlardan notlar.",
			"Hece vezni ve serbest nazım üzerine çalışan bir edebiyat sevdalısı.",
		},
		locations: []string{
			"İstanbul, Türkiye", "Ankara, Türkiye", "İzmir, Türkiye", "Bursa, Türkiye",
			"Antalya, Türkiye", "Eskişehir, Türkiye", "Trabzon, Türkiye", "Konya, Türkiye",
		},
		influences: []string{
			"Nazım Hikmet", "Orhan Veli", "Cemal Süreya", "Turgut Uyar",
			"Yahya Kemal", "Aşık Veysel", "Edip Cansever", "Gülten Akın",
		},
		titleAdj: []string{
			"İstanbul", "Ilık", "Yağmurlu", "Akşam", "Özgür", "Çiçekli", "Güneşli", "Sessiz",
			"Şehir", "İnce", "Karanlık", "Rüzgârlı", "Sonbahar", "Uzak", "Mavi", "Işıklı",
		},
		titleNoun: []string{
			"Şiir", "Irmak", "Şarkı", "İskele", "Sokak", "Bulut", "Defter", "Gölge",
			"Pencere", "Mevsim", "Çınar", "Liman", "Yolculuk", "Gecesi", "Bahçe", "Söz",
		},
		stanzas: []string{
			"İnce bir yağmur yağar İstanbul üstüne\nIlık bir rüzgâr eser akşamın yüzüne\nGüneş batarken uzak dağların ardına\nŞehir sessizce dalar kendi düşüne",
			"Çiçek açar bahçede eski bir çınar\nKuşlar kanat çırpar, gökyüzü yanar\nÖzgür bir türküdür dilde söylenen\nHer damla su gibi toprağa kanar",
			"Irmaklar taşar gider engin denize\nYıllar iz bırakır şu yorgun dize\nŞair kalem tutar gece yarısı\nUmut ışık saçar karanlık bize",
			"İskele başında bekler bir gemi\nRüzgâr savuruyor eski elemi\nGönlümün kıyısı durulmaz oldu\nSensiz geçemiyor ömrün dönemi",
			"Şu geniş ovada gölgeler uzar\nÇoban kavalında bir hüzün sızar\nIşıklar sönünce taş evlerde tek\nYıldızlar göklere destanlar yazar",
			"Öğle sıcağında sustu sokaklar\nKaldırım taşında soldu yapraklar\nYağmur bekleyen şu kuru dallarda\nHâlâ bir umudu saklar topraklar",
			"Pencere önünde soğuyan kahve\nİçimde biriken eski bir sahne\nKelimeler yetmez anlatmaya hiç\nKalbimin sesini dinle bu gece",
			"Ağaçlar eğilir kış rüzgârında\nBuz tutar dereler dağ kenarında\nBaharı özleyen her küçük tomurcuk\nSabırla bekler gün ağarışında",
			"Kırmızı fenerler yanar limanda\nDalgalar köpürür engin ummanda\nİsmini fısıldar gece suları\nHatıran yaşar her geçen zamanda",
			"Şafak sökmeden uyanır martılar\nMaviye boyanır bütün kıyılar\nBir yeni başlangıç doğar ufukta\nSilinir içimizdeki kaygılar",
		},
		rawTags: []string{
			"şiir", "İstanbul", "Işık", "yağmur", "akşam", "özgürlük", "çiçek", "güneş",
			"rüzgar", "hece", "uyak", "redif", "sonbahar", "ilkbahar", "deniz", "liman",
			"gece", "sabah", "umut", "hasret", "yolculuk", "edebiyat", "mısra", "kıta",
			"aşk", "hüzün", "doğa", "boğaz", "yıldız", "defter", "kalem", "ankara",
			"izmir", "ırmak", "kuşlar", "gölge", "zaman", "anı", "türkü", "sessizlik",
		},
		comments: []string{
			"Hece ölçüsünün akıcılığı ve İstanbul tasvirleri çok etkileyici.",
			"İkinci kıtadaki redif kullanımı gerçekten çok zarif olmuş.",
			"Yağmur ve akşam imgeleri çok doğal akmış, kaleminize sağlık.",
			"Türkçe ses uyumu dizelerde kendini hemen hissettiriyor.",
			"Son dize bütün şiirin duygusunu tek nefeste toplamış.",
			"Sade ama derin bir anlatım; keyifle okudum.",
		},
	},
	textnorm.LangBN: {
		displayFirst: []string{
			"অর্ণব", "তানিয়া", "সৌরভ", "নন্দিনী", "রাফি", "মিথিলা", "আরিফ", "শর্মিলা",
			"দীপ্ত", "ইশিতা", "সায়ন", "মেঘা", "তন্ময়", "অদিতি", "শুভ", "কবিতা",
		},
		displayLast: []string{
			"চৌধুরী", "মজুমদার", "ব্যানার্জী", "রহমান", "দাস", "সেন", "ভট্টাচার্য", "আহমেদ",
			"পাল", "মুখার্জী", "করিম", "সরকার", "বসু", "হক",
		},
		bios: []string{
			"বর্ষার মেঘ, নদীর পাড় আর বাংলা ছন্দের অনুরাগী কবি।",
			"শহরের ব্যস্ত রাস্তায় দাঁড়িয়ে নিঃশব্দ পঙ্\u200cক্তি খুঁজে বেড়াই।",
			"মাত্রাবৃত্ত ও গদ্যকবিতার ছায়ায় জীবনের ছোট গল্প লিখি।",
			"নদীর চরে বিকেলের আলো আর শৈশবের স্মৃতি নিয়ে কবিতা।",
			"বইয়ের পাতায় আর পুরোনো গানের সুরে লেখা কিছু অক্ষর।",
			"বাংলা সাহিত্যের চিরায়ত ছন্দ ও আধুনিক ভাবনার সেতুবন্ধন।",
		},
		locations: []string{
			"ঢাকা, বাংলাদেশ", "কলকাতা, ভারত", "চট্টগ্রাম, বাংলাদেশ", "শান্তিনিকেতন, ভারত",
			"সিলেট, বাংলাদেশ", "রাজশাহী, বাংলাদেশ", "খুলনা, বাংলাদেশ", "হাওড়া, ভারত",
		},
		influences: []string{
			"রবীন্দ্রনাথ ঠাকুর", "কাজী নজরুল ইসলাম", "জীবনানন্দ দাশ", "শামসুর রাহমান",
			"সুকান্ত ভট্টাচার্য", "শক্তি চট্টোপাধ্যায়", "আল মাহমুদ", "জসীমউদ্\u200cদীন",
		},
		titleAdj: []string{
			"নীরব", "বর্ষার", "সোনালি", "মেঘলা", "শেষ", "ভোরের", "পুরোনো", "অজানা",
			"নীল", "হৃদয়ের", "দূর", "শান্ত", "রঙিন", "গভীর", "ক্লান্ত", "মায়াবী",
		},
		titleNoun: []string{
			"পাড়া", "নদী", "বাতাস", "চিঠি", "সন্ধ্যা", "আলো", "শহর", "আকাশ",
			"কবিতা", "তীর", "ছায়া", "রাত", "স্বপ্ন", "ঘাট", "গান", "সময়",
		},
		stanzas: []string{
			"নদীর পাড়ে নীরব সন্ধ্যায় বাজে দূর বাঁশি\nমেঘের আড়ালে লুকিয়ে থাকে ভোরের মৃদু হাসি\nপুরোনো ঘাটের ভাঙা সিঁড়িতে জমেছে শ্যাওলা\nতবুও মন চায় ফিরে যেতে সেই পাড়ার বাসি",
			"বৃষ্টি নামে টিনের চালে গানের মতো সুরে\nমায়া ভরা চোখ দুটি আজ তাকিয়ে থাকে দূরে\nপুকুর জলে ভাসে কাগজের ছোট্ট ভেলাখানি\nশৈশবের দিনগুলো সব আসে আবার ঘুরে",
			"র\u200D্যাপিড শহরের কোলাহল থামে গভীর রাতে\nজ্বলে ওঠে ছোট্ট আলো আমার ঘরের পাতে\nকলমের ডগায় জমে থাকা নীরব যত কথা\nছন্দ হয়ে ঝরে পড়ে সাদা খাতার সাথে",
			"হৃদয় আমার উড়তে চায় মুক্ত পাখির ডানায়\nসোনালি রোদ খেলা করে সবুজ ধানের ছানায়\nপথের বাঁকে দাঁড়িয়ে আছে প্রাচীন বটের গাছ\nবাতাস এসে ফিসফিসিয়ে নতুন খবর জানায়",
			"অন্ধকারের পর্দা ছিঁড়ে সূর্য ওঠে পূবে\nকুয়াশা সব মিলিয়ে যায় নদীর শীতল ডুবে\nহাঁটতে হাঁটতে ক্লান্ত পথিক পায় যে ছায়াখানি\nআশার প্রদীপ জ্বলে ওঠে প্রাণের গহিন কূবে",
			"বড়ো রাস্তার মোড়ে মোড়ে জ্বলে রাতের বাতি\nনিঃসঙ্গ এই পথচলায় শব্দই আমার সাথী\nসময় বয়ে যায় স্রোতের মতো থামে না কারও তরে\nতবু স্মৃতির ঘরে আজও বুনি স্বপ্নেরই পাটি",
			"শরৎ এলে কাশফুল দোলে নদীর দুই তীরে\nসাদা মেঘের ভেলা ভাসে নীল আকাশের নীড়ে\nশিউলি ফুলের গন্ধে ভরে ভোরের নরম হাওয়া\nমন ছুটে যায় অচিন দেশে বাঁধন ছিঁড়ে ছিঁড়ে",
			"বইয়ের পাতায় শুকনো গোলাপ আজও কথা কয়\nভালোবাসার ছোট্ট চিঠি হারায় না তো ক্ষয়\nজানলা খুলে তাকিয়ে দেখি তারার মেলা আকাশে\nনীরব রাতের কাব্যগুলো হয়ে ওঠে অক্ষয়",
			"ক্লান্ত বিকেল নেমে আসে স্টেশনের প্ল্যাটফর্মে\nঅচেনা মুখ হারিয়ে যায় জীবনেরই কর্মে\nকেউ বা লেখে নতুন গল্প, কেউ বা ভোলে নাম\nতবু মানুষ খুঁজে ফেরে শান্তি আপন মর্মে",
			"মাটির গন্ধে মিশে আছে প্রথম বৃষ্টির ফোঁটা\nসবুজ পাতায় ঝিকমিক করে রোদের সোনালি ছটা\nভালো থেকো দূর প্রবাসের অচেনা সেই বন্ধু\nতোমার নামে লিখে দিলাম আজকের কবিতা গোটা",
		},
		rawTags: []string{
			"কবিতা", "বাংলা", "বর্ষা", "নদী", "পাড়া", "মায়া", "সন্ধ্যা", "ভোর",
			"আকাশ", "মেঘ", "স্বপ্ন", "ছন্দ", "মাত্রা", "শহর", "স্মৃতি", "ভালোবাসা",
			"বাতাস", "রাত", "আলো", "শরৎ", "বসন্ত", "চিঠি", "গান", "নীরবতা",
			"ঢাকা", "কলকাতা", "হৃদয়", "কাব্য", "সুর", "প্রকৃতি", "পাখি", "তীর",
			"অপেক্ষা", "জোছনা", "ফাগুন", "জীবন", "সময়", "পঙ্ক্তি", "কলম", "খাতা",
		},
		comments: []string{
			"খুব সুন্দর ছন্দ ও শব্দের গাঁথুনি, পড়তে দারুণ লাগল।",
			"নদীর পাড় আর সন্ধ্যার ছবিটা ভীষণ জীবন্ত হয়ে উঠেছে।",
			"শেষ পঙ্\u200cক্তিটি মন ছুঁয়ে গেল, চমৎকার লিখেছেন।",
			"কবিতার মাত্রা ও ধ্বনিমাধুর্য সত্যিই প্রশংসনীয়।",
			"বর্ষার আমেজ আর শৈশবের স্মৃতি খুব সুন্দরভাবে ফুটে উঠেছে।",
			"অসাধারণ অনুভূতি ও গভীর ব্যঞ্জনা রয়েছে পুরো রচনায়।",
		},
	},
	textnorm.LangAR: {
		displayFirst: []string{
			"زيد", "ليلى", "طارق", "سلمى", "عمر", "نورا", "كريم", "رنا",
			"حسام", "داليا", "مازن", "هند", "خالد", "مريم", "أمين", "ياسمين",
		},
		displayLast: []string{
			"المصري", "الشامي", "الحسيني", "الأندلسي", "التميمي", "البغدادي", "المغربي", "النجدي",
			"القرشي", "العامري", "الأنصاري", "الزهيري", "المنصور", "الحكيم",
		},
		bios: []string{
			"شاعر يكتب في بحور الخليل والقافية الكلاسيكية والتفعيلة الحديثة.",
			"مقاطع شعرية عن الفجر والبحر وذاكرة المدن القديمة.",
			"باحث في العروض العربي وجماليات الروي والوزن.",
			"أجمع القصائد المكتوبة على ضوء المصباح في ليالي الشتاء.",
			"عاشق للغة الضاد والبيان العربي والشعر الموزون.",
			"خواطر وقصائد منسوجة بين الحنين وصوت المطر.",
		},
		locations: []string{
			"القاهرة، مصر", "دمشق، سوريا", "بغداد، العراق", "الرباط، المغرب",
			"عمّان، الأردن", "بيروت، لبنان", "تونس، تونس", "الرياض، السعودية",
		},
		influences: []string{
			"المتنبي", "نزار قباني", "محمود درويش", "أحمد شوقي",
			"بدر شاكر السياب", "عنترة بن شداد", "فدوى طوقان", "امرؤ القيس",
		},
		titleAdj: []string{
			"أَمَل", "إِشْراق", "آفاق", "صَمْت", "أَطْياف", "مَطَر", "لَيْل", "فَجْر",
			"غُرْبَة", "حَنِين", "ضِياء", "بَحْر", "سَماء", "ذِكْرَى", "رِياح", "نُور",
		},
		titleNoun: []string{
			"القَصِيدَة", "المَدِينَة", "السَّاحِل", "الكِتَاب", "القَمَر", "الدَّرْب", "المَسَاء", "النَّهْر",
			"الأُفُق", "النَّافِذَة", "الشَّجَر", "الصَّدَى", "القَلْب", "المَوْج", "السَّفَر", "المَكَان",
		},
		stanzas: []string{
			"أَشْرَقَ النُّورُ في رِحابِ السَّماءِ\nوَتَهادى النَّسيمُ عِنْدَ المَساءِ\nكُلُّ قَلْبٍ يَصْبُو إِلى فَجْرِ حُبٍّ\nيَمْلَأُ الأَرْضَ بِالرِّضا وَالصَّفاءِ",
			"سَأَلْتُ البَحْرَ عَنْ أَخْبارِ مَنْ رَحَلُوا\nفَقالَ المَوْجُ إِنَّ الشَّوْقَ يَتَّصِلُ\nإذا غابَتْ وُجُوهُ الأَهْلِ عَنْ نَظَرِي\nفَفي صَدْرِي لَهُمْ مَأْوًى وَمُعْتَزَلُ",
			"كَتَبْتُ على جِدارِ الصَّمْتِ قافِيَتي\nوَعَلَّقْتُ المَصابِيحَ في زاوِيَتي\nلَعَلَّ العابِرينَ إذا تَأَمَّلُوها\nيَرَوْنَ البَدْرَ يَسْطَعُ في حِكايتي",
			"مَضى اللَّيْلُ الطَّويلُ وَلاحَ فَجْرٌ\nوَأَزْهَرَ في رُبى الأَوْطانِ زَهْرُ\nنَسِيرُ على دُروبِ الحُلْمِ جَمْعًا\nوَفي أَعْماقِنا عَزْمٌ وَصَبْرُ",
			"تَغَنَّتْ بِالصَّباحِ طُيورُ وَادِينا\nوَأَيْقَظَتِ النَّدى فَوْقَ الرَّوابِينا\nأَيا شَمْسَ المَحَبَّةِ لا تَغِيبي\nفَإِنَّ الضَّوْءَ يَبْني ما يُواسِينا",
			"على شَطِّ الخَليجِ وَقَفْتُ أَرْقُبُهُ\nوَمَوْجُ الماءِ يَدْنُو ثُمَّ يَجْذِبُهُ\nكَأَنَّ الأُفْقَ مِرْآةٌ لِأَسْرارِي\nيُبَدِّدُ وَحْشَتي حِينَ أُخاطِبُهُ",
			"قَصِيدَةُ حُبٍّ في كِتابٍ قَديمِ\nتُعيدُ لَنا ذِكْرَى الزَّمانِ الكَريمِ\nحُروفٌ مِنَ الذَّهَبِ المُصَفَّى\nتُضِيءُ الدَّرْبَ في اللَّيْلِ البَهِيمِ",
			"إِلى أَيْنَ المَسيرُ وَقَدْ تَعِبْنا\nمِنَ الأَسْفارِ في ماضٍ كَتَبْنا\nنُفَتِّشُ في السُّطورِ عَنِ الأَماني\nوَنَسْأَلُ هَلْ يَعُودُ الذي وَهَبْنا",
			"هَطَلَ المَطَرُ الغَزيرُ على المَدِينَةِ\nفَأَحْيا كُلَّ أَزْهارِ السَّكِينَةِ\nوَعادَ الغائِبونَ إِلى الدِّيارِ\nبِقَلْبٍ عامِرٍ نَبَذَ الضَّغِينَةَ",
			"تُناجي النَّجْمَ عَيْنُ المُسْتَهامِ\nوَتَرْسُمُ طَيْفَهُ فَوْقَ الغَمامِ\nإذا نَطَقَ الهَوى بِالصِّدْقِ يَوْمًا\nتَلاشَتْ حَيْرَتي بَعْدَ الكَلامِ",
		},
		rawTags: []string{
			"شعر", "قصيدة", "قافية", "عروض", "أدب", "أمل", "مساء", "فجر",
			"بحر", "مطر", "وطن", "حنين", "سفر", "نور", "صمت", "ليل",
			"كتاب", "قمر", "غربة", "ربيع", "قلب", "نجوم", "ذكريات", "فصيح",
			"عمودي", "تفعيلة", "بلاغة", "حكمة", "صباح", "مدينة", "ساحل", "أفق",
			"نسيم", "غمام", "روي", "شوق", "إشراق", "آفاق", "وداع", "لقاء",
		},
		comments: []string{
			"قصيدة جزلة الألفاظ، أحسنت اختيار الروي والقافية.",
			"انسيابية جميلة في البيت الأول وصورة شعرية بديعة.",
			"أعجبني توظيف البحر والوزن دون أي تكلف.",
			"مطلع مؤثر يأخذ القارئ مباشرة إلى أجواء النص.",
			"تناسق القافية في الأبيات يمنح القصيدة إيقاعًا رصينًا.",
			"نص عذب يجمع بين أصالة اللغة ودفء المعنى.",
		},
	},
}

type seedTag struct {
	NormalizedTag string
	DisplayTag    string
	Language      string
}

func buildTagCatalog() ([]seedTag, map[string][]int) {
	seen := make(map[string]struct{}, 220)
	tags := make([]seedTag, 0, 220)
	byLang := make(map[string][]int, len(supportedLanguages))

	for _, lang := range supportedLanguages {
		c := corpora[lang]
		valid, errMsg := poems.ValidateHashtags(nil)
		_ = valid
		_ = errMsg
		for _, raw := range c.rawTags {
			// Validate one by one using ValidateHashtags so we obey identical rules (1..30 runes).
			validated, msg := poems.ValidateHashtags([]string{raw})
			if msg != "" || len(validated) != 1 {
				continue
			}
			nt := validated[0].NormalizedTag
			if _, exists := seen[nt]; exists {
				continue
			}
			seen[nt] = struct{}{}
			idx := len(tags)
			tags = append(tags, seedTag{
				NormalizedTag: nt,
				DisplayTag:    validated[0].DisplayTag,
				Language:      lang,
			})
			byLang[lang] = append(byLang[lang], idx)
		}
	}
	return tags, byLang
}

func buildDisplayName(rng *rand.Rand, lang string, idx int) string {
	c := corpora[lang]
	first := c.displayFirst[rng.IntN(len(c.displayFirst))]
	last := c.displayLast[rng.IntN(len(c.displayLast))]
	name := fmt.Sprintf("%s %s", first, last)
	if utf8.RuneCountInString(name) > 60 {
		runes := []rune(name)
		name = string(runes[:60])
	}
	if idx%10 == 0 && utf8.RuneCountInString(name) <= 52 {
		name = fmt.Sprintf("%s (%d)", name, idx+1)
	}
	return name
}

func buildPoemTitle(rng *rand.Rand, lang string, idx int) string {
	c := corpora[lang]
	adj := c.titleAdj[rng.IntN(len(c.titleAdj))]
	noun := c.titleNoun[rng.IntN(len(c.titleNoun))]
	title := textnorm.NormalizeNFC(fmt.Sprintf("%s %s #%d", adj, noun, idx+1))
	if utf8.RuneCountInString(title) > 120 {
		runes := []rune(title)
		title = strings.TrimSpace(string(runes[:120]))
	}
	return title
}

func buildPoemContent(rng *rand.Rand, lang string) string {
	c := corpora[lang]
	stanzaCount := 2 + rng.IntN(3) // 2..4 stanzas
	parts := make([]string, 0, stanzaCount)
	for i := 0; i < stanzaCount; i++ {
		parts = append(parts, c.stanzas[rng.IntN(len(c.stanzas))])
	}
	content := poems.NormalizePoemContent(strings.Join(parts, "\n\n"))
	if utf8.RuneCountInString(content) > 15000 {
		runes := []rune(content)
		content = strings.TrimSpace(string(runes[:15000]))
	}
	return content
}

func buildInfluences(rng *rand.Rand, lang string) []string {
	c := corpora[lang]
	count := 1 + rng.IntN(3)
	out := make([]string, 0, count)
	used := make(map[int]struct{}, count)
	for len(out) < count {
		pick := rng.IntN(len(c.influences))
		if _, ok := used[pick]; ok {
			continue
		}
		used[pick] = struct{}{}
		out = append(out, c.influences[pick])
	}
	return out
}

func buildSelectedLanguages(rng *rand.Rand, primary string) []string {
	count := 1 + rng.IntN(3) // 1..3 distinct languages including primary
	out := []string{primary}
	if count == 1 {
		return out
	}
	candidates := make([]string, 0, len(supportedLanguages)-1)
	for _, l := range supportedLanguages {
		if l != primary {
			candidates = append(candidates, l)
		}
	}
	rng.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})
	out = append(out, candidates[:count-1]...)
	return out
}

func buildSecondaryLanguages(rng *rand.Rand, primary string) []string {
	roll := rng.IntN(100)
	var count int
	switch {
	case roll < 75:
		count = 0
	case roll < 92:
		count = 1
	default:
		count = 2
	}
	if count == 0 {
		return []string{}
	}
	candidates := make([]string, 0, len(supportedLanguages)-1)
	for _, l := range supportedLanguages {
		if l != primary {
			candidates = append(candidates, l)
		}
	}
	rng.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})
	return candidates[:count]
}
