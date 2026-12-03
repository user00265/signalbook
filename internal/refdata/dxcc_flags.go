package refdata

import "strings"

// dxccFlagCodes maps ADIF DXCC entity numbers to lowercase ISO 3166-1 alpha-2
// or ISO 3166-2 subdivision codes supported by the bundled flag-icons SVG set.
// Adapted from Wavelog's DxccFlag table (MIT) and extended with territories
// and UK subdivisions so every active DXCC entity renders a flag.
var dxccFlagCodes = map[int]string{
	1:   "ca",     // CANADA
	3:   "af",     // AFGHANISTAN
	4:   "mu",     // AGALEGA & ST BRANDON ISLANDS
	5:   "ax",     // ALAND ISLANDS
	6:   "us",     // ALASKA
	7:   "al",     // ALBANIA
	8:   "sc",     // ALDABRA
	9:   "as",     // AMERICAN SAMOA
	10:  "tf",     // AMSTERDAM & ST PAUL ISLANDS
	11:  "in",     // ANDAMAN & NICOBAR ISLANDS
	12:  "ai",     // ANGUILLA
	13:  "aq",     // ANTARCTICA
	14:  "am",     // ARMENIA
	15:  "ru",     // ASIATIC RUSSIA
	16:  "nz",     // NEW ZEALAND SUBANTARCTIC ISLANDS
	17:  "ve",     // AVES ISLAND
	18:  "az",     // AZERBAIJAN
	19:  "co",     // BAJO NUEVO
	20:  "um",     // BAKER HOWLAND ISLANDS
	21:  "es",     // BALEARIC ISLANDS
	22:  "pw",     // PALAU
	23:  "io",     // BLENHEIM REEF
	24:  "bv",     // BOUVET ISLAND
	27:  "by",     // BELARUS
	28:  "cv",     // CANAL ZONE
	29:  "ic",     // CANARY ISLANDS
	31:  "ki",     // CENTRAL KIRIBATI
	32:  "es",     // CEUTA & MELILLA
	33:  "io",     // CHAGOS ISLANDS
	34:  "nz",     // CHATHAM ISLAND
	35:  "cx",     // CHRISTMAS ISLAND
	36:  "cp",     // CLIPPERTON ISLAND
	37:  "cr",     // COCOS ISLAND
	38:  "cc",     // COCOS (KEELING) ISLAND
	39:  "km",     // COMORO ISLANDS
	40:  "gr",     // CRETE
	41:  "tf",     // CROZET ISLAND
	43:  "pr",     // DESECHEO ISLAND
	44:  "sc",     // DESROCHES
	45:  "gr",     // DODECANESE
	46:  "my",     // EAST MALAYSIA
	47:  "cl",     // EASTER ISLAND
	48:  "ki",     // EASTERN KIRIBATI
	49:  "gq",     // EQUATORIAL GUINEA
	50:  "mx",     // MEXICO
	51:  "er",     // ERITREA
	52:  "ee",     // ESTONIA
	53:  "et",     // ETHIOPIA
	54:  "ru",     // EUROPEAN RUSSIA
	55:  "sc",     // FARQUHAR
	56:  "br",     // FERNANDO DE NORONHA
	60:  "bs",     // BAHAMAS
	61:  "ru",     // FRANZ JOSEF LAND
	62:  "bb",     // BARBADOS
	63:  "gf",     // FRENCH GUIANA
	64:  "bm",     // BERMUDA
	65:  "vg",     // BRITISH VIRGIN ISLANDS
	66:  "bz",     // BELIZE
	69:  "ky",     // CAYMAN ISLANDS
	70:  "cu",     // CUBA
	71:  "ec",     // GALAPAGOS ISLANDS
	72:  "do",     // DOMINICAN REPUBLIC
	74:  "sv",     // EL SALVADOR
	75:  "ge",     // GEORGIA
	76:  "gt",     // GUATEMALA
	77:  "gd",     // GRENADA
	78:  "ht",     // HAITI
	79:  "gp",     // GUADELOUPE
	80:  "hn",     // HONDURAS
	81:  "de",     // GERMANY
	82:  "jm",     // JAMAICA
	84:  "mq",     // MARTINIQUE
	85:  "cw",     // BONAIRE, CURACAO (NETH ANTILLES)
	86:  "ni",     // NICARAGUA
	88:  "pa",     // PANAMA
	89:  "tc",     // TURKS & CAICOS ISLANDS
	90:  "tt",     // TRINIDAD & TOBAGO
	91:  "aw",     // ARUBA
	93:  "tf",     // GEYSER REEF
	94:  "ag",     // ANTIGUA & BARBUDA
	95:  "dm",     // DOMINICA
	96:  "ms",     // MONTSERRAT
	97:  "lc",     // SAINT LUCIA
	98:  "vc",     // SAINT VINCENT
	99:  "tf",     // GLORIOSO ISLAND
	100: "ar",     // ARGENTINA
	103: "gu",     // GUAM
	104: "bo",     // BOLIVIA
	105: "us",     // GUANTANAMO BAY
	106: "gg",     // GUERNSEY
	107: "gn",     // GUINEA
	108: "br",     // BRAZIL
	109: "gw",     // GUINEA-BISSAU
	110: "us",     // HAWAII
	111: "hm",     // HEARD ISLAND
	112: "cl",     // CHILE
	114: "im",     // ISLE OF MAN
	116: "co",     // COLOMBIA
	117: "un",     // ITU HQ
	118: "sj",     // JAN MAYEN
	120: "ec",     // ECUADOR
	122: "je",     // JERSEY
	123: "um",     // JOHNSTON ISLAND
	124: "tf",     // JUAN DE NOVA, EUROPA
	125: "cl",     // JUAN FERNANDEZ ISLANDS
	126: "ru",     // KALININGRAD
	129: "gy",     // GUYANA
	130: "kz",     // KAZAKHSTAN
	131: "tf",     // KERGUELEN ISLAND
	132: "py",     // PARAGUAY
	133: "nz",     // KERMADEC ISLAND
	134: "um",     // KINGMAN REEF
	135: "kg",     // KYRGYZSTAN
	136: "pe",     // PERU
	137: "kr",     // REPUBLIC OF KOREA
	138: "us",     // KURE ISLAND
	140: "sr",     // SURINAME
	141: "fk",     // FALKLAND ISLANDS
	142: "in",     // LAKSHADWEEP ISLANDS
	143: "la",     // LAOS
	144: "uy",     // URUGUAY
	145: "lv",     // LATVIA
	146: "lt",     // LITHUANIA
	147: "au",     // LORD HOWE ISLAND
	148: "ve",     // VENEZUELA
	149: "pt",     // AZORES
	150: "au",     // AUSTRALIA
	151: "ru",     // MALYJ VYSOTSKIJ ISLAND
	152: "mo",     // MACAO
	153: "au",     // MACQUARIE ISLAND
	154: "ye",     // YEMEN ARAB REPUBLIC
	155: "my",     // MALAYA
	157: "nr",     // NAURU
	158: "vu",     // VANUATU
	159: "mv",     // MALDIVES
	160: "to",     // TONGA
	161: "co",     // MALPELO ISLAND
	162: "nc",     // NEW CALEDONIA
	163: "pg",     // PAPUA NEW GUINEA
	165: "mu",     // MAURITIUS ISLAND
	166: "mp",     // MARIANA ISLANDS
	167: "ax",     // MARKET REEF
	168: "mh",     // MARSHALL ISLANDS
	169: "yt",     // MAYOTTE
	170: "nz",     // NEW ZEALAND
	171: "au",     // MELLISH REEF
	172: "pn",     // PITCAIRN ISLAND
	173: "fm",     // MICRONESIA
	174: "um",     // MIDWAY ISLAND
	175: "pf",     // FRENCH POLYNESIA
	176: "fj",     // FIJI ISLANDS
	177: "jp",     // MINAMI TORISHIMA
	179: "md",     // MOLDOVA
	180: "gr",     // MOUNT ATHOS
	181: "mz",     // MOZAMBIQUE
	182: "um",     // NAVASSA ISLAND
	185: "sb",     // SOLOMON ISLANDS
	186: "ca",     // NEWFOUNDLAND LABRADOR
	187: "ne",     // NIGER
	188: "nu",     // NIUE
	189: "nf",     // NORFOLK ISLAND
	190: "ws",     // SAMOA
	191: "ck",     // NORTH COOK ISLANDS
	192: "jp",     // OGASAWARA
	193: "jp",     // OKINAWA
	194: "jp",     // OKINO TORI-SHIMA
	195: "gq",     // ANNOBON
	196: "ps",     // PALESTINE (DELETED)
	197: "um",     // PALMYRA & JARVIS ISLANDS
	199: "no",     // PETER 1 ISLAND
	201: "za",     // PRINCE EDWARD & MARION ISLANDS
	202: "pr",     // PUERTO RICO
	203: "ad",     // ANDORRA
	204: "mx",     // REVILLAGIGEDO
	205: "sh-ac",  // ASCENSION ISLAND
	206: "at",     // AUSTRIA
	207: "mu",     // RODRIGUEZ ISLAND
	209: "be",     // BELGIUM
	211: "ca",     // SABLE ISLAND
	212: "bg",     // BULGARIA
	213: "mf",     // SAINT MARTIN
	214: "fr",     // CORSICA
	215: "cy",     // CYPRUS
	216: "co",     // SAN ANDRES ISLAND
	217: "cl",     // SAN FELIX ISLANDS
	218: "cz",     // CZECHOSLOVAKIA
	219: "st",     // SAO TOME & PRINCIPE
	220: "my",     // SARAWAK
	221: "dk",     // DENMARK
	222: "fo",     // FAROE ISLANDS
	223: "gb-eng", // ENGLAND
	224: "fi",     // FINLAND
	225: "it",     // SARDINIA
	227: "fr",     // FRANCE
	228: "co",     // SERRANA BANK & RONCADOR CAY
	229: "de",     // GERMAN DEMOCRATIC REPUBLIC
	230: "de",     // FEDERAL REPUBLIC OF GERMANY
	232: "so",     // SOMALIA
	233: "gi",     // GIBRALTAR
	234: "ck",     // SOUTH COOK ISLANDS
	235: "gs",     // SOUTH GEORGIA ISLAND
	236: "gr",     // GREECE
	237: "gl",     // GREENLAND
	238: "aq",     // SOUTH ORKNEY ISLANDS
	239: "hu",     // HUNGARY
	240: "gs",     // SOUTH SANDWICH ISLANDS
	241: "aq",     // SOUTH SHETLAND ISLANDS
	242: "is",     // ICELAND
	243: "ye",     // PEOPLE'S DEM REP OF YEMEN
	244: "ss",     // SOUTHERN SUDAN
	245: "ie",     // IRELAND
	246: "mt",     // SOV MILITARY ORDER OF MALTA
	248: "it",     // ITALY
	249: "kn",     // SAINT KITTS & NEVIS
	250: "sh-hl",  // SAINT HELENA
	251: "li",     // LIECHTENSTEIN
	252: "ca",     // SAINT PAUL ISLAND
	253: "pm",     // SAINT PETER AND PAUL ROCKS
	254: "lu",     // LUXEMBOURG
	255: "sx",     // SINT MAARTEN, SABA, ST EUSTATIUS
	256: "pt",     // MADEIRA ISLANDS
	257: "mt",     // MALTA
	258: "sr",     // SUMATRA
	259: "sj",     // SVALBARD
	260: "mc",     // MONACO
	261: "hn",     // SWAN ISLAND
	262: "tj",     // TAJIKISTAN
	263: "nl",     // NETHERLANDS
	265: "gb-nir", // NORTHERN IRELAND
	266: "no",     // NORWAY
	269: "pl",     // POLAND
	270: "tk",     // TOKELAU ISLANDS
	272: "pt",     // PORTUGAL
	273: "br",     // TRINDADE & MARTIM VAZ ISLANDS
	274: "sh-ta",  // TRISTAN DA CUNHA & GOUGH ISLANDS
	275: "ro",     // ROMANIA
	276: "tf",     // TROMELIN ISLAND
	277: "pm",     // SAINT PIERRE & MIQUELON
	278: "sm",     // SAN MARINO
	279: "gb-sct", // SCOTLAND
	280: "tm",     // TURKMENISTAN
	281: "es",     // SPAIN
	282: "tv",     // TUVALU
	283: "gb",     // UK BASES ON CYPRUS
	284: "se",     // SWEDEN
	285: "vi",     // US VIRGIN ISLANDS
	286: "ug",     // UGANDA
	287: "ch",     // SWITZERLAND
	288: "ua",     // UKRAINE
	289: "un",     // UNITED NATIONS HQ
	291: "us",     // UNITED STATES OF AMERICA
	292: "uz",     // UZBEKISTAN
	293: "vn",     // VIET NAM
	294: "gb-wls", // WALES
	295: "va",     // VATICAN CITY
	296: "rs",     // SERBIA
	297: "um",     // WAKE ISLAND
	298: "wf",     // WALLIS & FUTUNA ISLANDS
	299: "my",     // WEST MALAYSIA
	301: "ki",     // WESTERN KIRIBATI
	302: "eh",     // WESTERN SAHARA
	303: "au",     // WILLIS ISLAND
	304: "bh",     // BAHRAIN
	305: "bd",     // BANGLADESH
	306: "bt",     // BHUTAN
	307: "tz",     // ZANZIBAR
	308: "cr",     // COSTA RICA
	309: "mm",     // MYANMAR
	312: "kh",     // CAMBODIA
	315: "lk",     // SRI LANKA
	318: "cn",     // CHINA
	321: "hk",     // HONG KONG
	324: "in",     // INDIA
	327: "id",     // INDONESIA
	330: "ir",     // IRAN
	333: "iq",     // IRAQ
	336: "il",     // ISRAEL
	339: "jp",     // JAPAN
	342: "jo",     // JORDAN
	344: "kp",     // DPRK (NORTH KOREA)
	345: "bn",     // BRUNEI
	348: "kw",     // KUWAIT
	354: "lb",     // LEBANON
	363: "mn",     // MONGOLIA
	369: "np",     // NEPAL
	370: "om",     // OMAN
	372: "pk",     // PAKISTAN
	375: "ph",     // PHILIPPINES
	376: "qa",     // QATAR
	378: "sa",     // SAUDI ARABIA
	379: "sc",     // SEYCHELLES ISLANDS
	381: "sg",     // SINGAPORE
	382: "dj",     // DJIBOUTI
	384: "sy",     // SYRIA
	386: "tw",     // TAIWAN
	387: "th",     // THAILAND
	390: "tr",     // TURKEY
	391: "ae",     // UNITED ARAB EMIRATES
	400: "dz",     // ALGERIA
	401: "ao",     // ANGOLA
	402: "bw",     // BOTSWANA
	404: "bi",     // BURUNDI
	406: "cm",     // CAMEROON
	408: "cf",     // CENTRAL AFRICAN REPUBLIC
	409: "cv",     // CAPE VERDE
	410: "td",     // CHAD
	411: "km",     // COMOROS
	412: "cg",     // REPUBLIC OF THE CONGO
	414: "cd",     // DEM. REP. OF THE CONGO
	416: "bj",     // BENIN
	420: "ga",     // GABON
	422: "gm",     // THE GAMBIA
	424: "gh",     // GHANA
	428: "ci",     // COTE D'IVOIRE
	430: "ke",     // KENYA
	432: "ls",     // LESOTHO
	434: "lr",     // LIBERIA
	436: "ly",     // LIBYA
	438: "mg",     // MADAGASCAR
	440: "mw",     // MALAWI
	442: "ml",     // MALI
	444: "mr",     // MAURITANIA
	446: "ma",     // MOROCCO
	450: "ng",     // NIGERIA
	452: "zw",     // ZIMBABWE
	453: "re",     // REUNION ISLAND
	454: "rw",     // RWANDA
	456: "sn",     // SENEGAL
	458: "sl",     // SIERRA LEONE
	460: "fj",     // ROTUMA
	462: "za",     // REPUBLIC OF SOUTH AFRICA
	464: "na",     // NAMIBIA
	466: "sd",     // SUDAN
	468: "sz",     // KINGDOM OF ESWATINI
	470: "tz",     // TANZANIA
	474: "tn",     // TUNISIA
	478: "eg",     // EGYPT
	480: "bf",     // BURKINA FASO
	482: "zm",     // ZAMBIA
	483: "tg",     // TOGO
	488: "na",     // WALVIS BAY
	489: "fj",     // CONWAY REEF
	490: "ki",     // BANABA ISLAND
	492: "ye",     // YEMEN
	493: "na",     // PENGUIN ISLANDS
	497: "hr",     // CROATIA
	499: "si",     // SLOVENIA
	501: "ba",     // BOSNIA-HERZEGOVINA
	502: "mk",     // NORTH MACEDONIA
	503: "cz",     // CZECH REPUBLIC
	504: "sk",     // SLOVAK REPUBLIC
	505: "tw",     // PRATAS ISLAND
	507: "sb",     // TEMOTU PROVINCE
	508: "pf",     // AUSTRAL ISLANDS
	509: "pf",     // MARQUESAS ISLANDS
	510: "ps",     // PALESTINE
	511: "tl",     // TIMOR-LESTE
	512: "nc",     // CHESTERFIELD ISLANDS
	513: "pn",     // DUCIE ISLAND
	514: "me",     // MONTENEGRO
	515: "as",     // SWAINS ISLAND
	516: "bl",     // SAINT BARTHELEMY
	517: "cw",     // CURACAO
	518: "sx",     // SINT MAARTEN
	519: "bq",     // SABA & ST EUSTATIUS
	520: "bq",     // BONAIRE
	521: "ss",     // REPUBLIC OF SOUTH SUDAN
}

// DXCCCountryCode returns the lowercase flag-icons country/subdivision code
// for a DXCC ADIF entity number, or an empty string if unmapped.
func DXCCCountryCode(adif int) string {
	if adif <= 0 {
		return ""
	}
	return dxccFlagCodes[adif]
}

// primaryDXCCByISO maps ISO 3166-1 alpha-2 codes that have multiple DXCC
// entities (mainland + islands/territories) to their primary mainland entity.
var primaryDXCCByISO = map[string]int{
	"as": 9,   // American Samoa
	"au": 150, // Australia
	"bq": 520, // Bonaire
	"br": 108, // Brazil
	"ca": 1,   // Canada
	"cl": 112, // Chile
	"cn": 318, // China
	"co": 116, // Colombia
	"cr": 308, // Costa Rica
	"cz": 503, // Czech Republic
	"de": 230, // Federal Republic of Germany
	"ec": 120, // Ecuador
	"es": 281, // Spain
	"fi": 224, // Finland
	"fj": 176, // Fiji
	"fr": 227, // France
	"gb": 223, // England
	"gr": 236, // Greece
	"hn": 80,  // Honduras
	"in": 324, // India
	"it": 248, // Italy
	"jp": 339, // Japan
	"ki": 301, // Western Kiribati
	"mu": 165, // Mauritius
	"mx": 50,  // Mexico
	"my": 299, // West Malaysia
	"na": 464, // Namibia
	"nc": 162, // New Caledonia
	"no": 266, // Norway
	"nz": 170, // New Zealand
	"pf": 175, // French Polynesia
	"pn": 172, // Pitcairn Island
	"pr": 202, // Puerto Rico
	"ps": 510, // Palestine
	"pt": 272, // Portugal
	"ru": 54,  // European Russia
	"sb": 185, // Solomon Islands
	"sc": 379, // Seychelles
	"tw": 386, // Taiwan
	"tz": 470, // Tanzania
	"us": 291, // United States
	"ve": 148, // Venezuela
	"ye": 492, // Yemen
	"za": 462, // South Africa
}

var isoToSingleDXCC = func() map[string]int {
	m := make(map[string]int, len(dxccFlagCodes))
	for adif, code := range dxccFlagCodes {
		if _, multi := primaryDXCCByISO[code]; multi {
			continue
		}
		if prev, exists := m[code]; !exists || adif < prev {
			m[code] = adif
		}
	}
	return m
}()

// DXCCFromCountryCode resolves an ADIF DXCC entity number from an ISO 3166-1
// alpha-2 country code, optional state/subdivision code, and coordinates.
func DXCCFromCountryCode(countryCode, state string, lat, lon float64) int {
	cc := strings.ToLower(strings.TrimSpace(countryCode))
	if cc == "" {
		return 0
	}
	st := strings.ToUpper(strings.TrimSpace(state))

	switch cc {
	case "us":
		if st == "AK" || (lat > 51 && lon < -125) {
			return 6 // Alaska
		}
		if st == "HI" || (lat < 25 && lon < -150) {
			return 110 // Hawaii
		}
		return 291
	case "ru":
		if lat >= 54.0 && lat <= 55.5 && lon >= 19.5 && lon <= 23.0 {
			return 126 // Kaliningrad
		}
		if lon >= 60.0 {
			return 15 // Asiatic Russia
		}
		return 54 // European Russia
	case "gb":
		switch st {
		case "SCT":
			return 279 // Scotland
		case "WLS":
			return 294 // Wales
		case "NIR":
			return 265 // Northern Ireland
		default:
			return 223 // England
		}
	case "es":
		if st == "CN" || (lat < 30 && lon < -13) {
			return 29 // Canary Islands
		}
		if st == "IB" {
			return 21 // Balearic Islands
		}
		if st == "CE" || st == "ML" {
			return 32 // Ceuta & Melilla
		}
		return 281
	case "pt":
		if lon < -24.0 {
			return 149 // Azores
		}
		if lat < 34.0 {
			return 256 // Madeira Islands
		}
		return 272
	case "my":
		if lon > 108.0 {
			return 46 // East Malaysia
		}
		return 299 // West Malaysia
	case "it":
		if lon >= 8.0 && lon <= 10.0 && lat >= 38.8 && lat <= 41.4 {
			return 225 // Sardinia
		}
		return 248
	case "fr":
		if lon >= 8.4 && lon <= 9.6 && lat >= 41.3 && lat <= 43.1 {
			return 214 // Corsica
		}
		return 227
	}

	if adif, ok := primaryDXCCByISO[cc]; ok {
		return adif
	}
	return isoToSingleDXCC[cc]
}
