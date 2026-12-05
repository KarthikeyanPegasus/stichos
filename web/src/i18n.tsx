import { createContext, ReactNode, useContext, useEffect, useMemo, useState } from "react";

export type Language = "en" | "hi" | "ta" | "gu";

export const languages: { code: Language; label: string; english: string }[] = [
  { code: "en", label: "English", english: "English" },
  { code: "hi", label: "हिन्दी", english: "Hindi" },
  { code: "ta", label: "தமிழ்", english: "Tamil" },
  { code: "gu", label: "ગુજરાતી", english: "Gujarati" },
];

type Dictionary = Record<string, string>;

const en: Dictionary = {
  "nav.overview": "Overview", "nav.orders": "Orders", "nav.quotations": "Quotations",
  "nav.calendar": "Calendar", "nav.production": "Production", "nav.planning": "Planning",
  "nav.workforce": "Workforce", "nav.machines": "Machines", "nav.quality": "Quality",
  "nav.customers": "Customers", "nav.inventory": "Inventory", "nav.procurement": "Procurement",
  "nav.billing": "Billing", "nav.reports": "Reports", "nav.documents": "Documents",
  "nav.support": "Support", "nav.platform": "Platform", "nav.settings": "Settings",
  "nav.notifications": "Notifications",
  "group.workspace": "Workspace", "group.operations": "Operations", "group.business": "Business",
  "group.insights": "Insights", "group.system": "System",
  "common.search": "Search workspace", "common.shortcuts": "Shortcuts", "common.help": "Help & tours",
  "common.signOut": "Sign out", "common.loading": "Loading…", "common.tryAgain": "Try again",
  "common.errorTitle": "Something went wrong", "common.close": "Close",
  "shortcut.powerUser": "Power user", "shortcut.title": "Keyboard shortcuts",
  "shortcut.subtitle": "Navigate without leaving the keyboard.",
  "shortcut.goToPage": "Go to page", "shortcut.pressG": "Press g, then the page key.",
  "language.title": "Language", "language.description": "Choose the language for navigation and shared interface text on this device and workspace.",
  "language.saved": "Language preference saved.",
  "language.failed": "Could not save the language preference.",
};

const hi: Dictionary = {
  "nav.overview": "अवलोकन", "nav.orders": "ऑर्डर", "nav.quotations": "कोटेशन",
  "nav.calendar": "कैलेंडर", "nav.production": "उत्पादन", "nav.planning": "योजना",
  "nav.workforce": "कार्यबल", "nav.machines": "मशीनें", "nav.quality": "गुणवत्ता",
  "nav.customers": "ग्राहक", "nav.inventory": "इन्वेंटरी", "nav.procurement": "खरीद",
  "nav.billing": "बिलिंग", "nav.reports": "रिपोर्ट", "nav.documents": "दस्तावेज़",
  "nav.support": "सहायता", "nav.platform": "प्लेटफ़ॉर्म", "nav.settings": "सेटिंग्स",
  "nav.notifications": "सूचनाएं",
  "group.workspace": "कार्यक्षेत्र", "group.operations": "संचालन", "group.business": "व्यवसाय",
  "group.insights": "जानकारी", "group.system": "सिस्टम",
  "common.search": "कार्यक्षेत्र खोजें", "common.shortcuts": "शॉर्टकट", "common.help": "सहायता और टूर",
  "common.signOut": "साइन आउट", "common.loading": "लोड हो रहा है…", "common.tryAgain": "फिर प्रयास करें",
  "common.errorTitle": "कुछ गलत हो गया", "common.close": "बंद करें",
  "shortcut.powerUser": "पावर यूज़र", "shortcut.title": "कीबोर्ड शॉर्टकट",
  "shortcut.subtitle": "कीबोर्ड से ही नेविगेट करें।",
  "shortcut.goToPage": "पेज पर जाएं", "shortcut.pressG": "g दबाएं, फिर पेज की कुंजी।",
  "language.title": "भाषा", "language.description": "इस डिवाइस और कार्यक्षेत्र के लिए नेविगेशन की भाषा चुनें।",
  "language.saved": "भाषा प्राथमिकता सहेजी गई।",
  "language.failed": "भाषा प्राथमिकता सहेजी नहीं जा सकी।",
};

const ta: Dictionary = {
  "nav.overview": "மேலோட்டம்", "nav.orders": "ஆர்டர்கள்", "nav.quotations": "மேற்கோள்கள்",
  "nav.calendar": "நாட்காட்டி", "nav.production": "உற்பத்தி", "nav.planning": "திட்டமிடல்",
  "nav.workforce": "பணியாளர்", "nav.machines": "இயந்திரங்கள்", "nav.quality": "தரம்",
  "nav.customers": "வாடிக்கையாளர்கள்", "nav.inventory": "சரக்கு", "nav.procurement": "கொள்முதல்",
  "nav.billing": "பில்லிங்", "nav.reports": "அறிக்கைகள்", "nav.documents": "ஆவணங்கள்",
  "nav.support": "ஆதரவு", "nav.platform": "தளம்", "nav.settings": "அமைப்புகள்",
  "nav.notifications": "அறிவிப்புகள்",
  "group.workspace": "பணியிடம்", "group.operations": "செயல்பாடுகள்", "group.business": "வணிகம்",
  "group.insights": "நுண்ணறிவு", "group.system": "அமைப்பு",
  "common.search": "பணியிடத்தைத் தேடு", "common.shortcuts": "குறுக்குவழிகள்", "common.help": "உதவி மற்றும் சுற்றுப்பயணங்கள்",
  "common.signOut": "வெளியேறு", "common.loading": "ஏற்றுகிறது…", "common.tryAgain": "மீண்டும் முயற்சி",
  "common.errorTitle": "ஏதோ தவறு நடந்தது", "common.close": "மூடு",
  "shortcut.powerUser": "மேம்பட்ட பயனர்", "shortcut.title": "விசைப்பலகை குறுக்குவழிகள்",
  "shortcut.subtitle": "விசைப்பலகையிலிருந்து வழிசெலுத்துங்கள்.",
  "shortcut.goToPage": "பக்கத்திற்குச் செல்", "shortcut.pressG": "g அழுத்தி, பின் பக்க விசையை அழுத்துங்கள்.",
  "language.title": "மொழி", "language.description": "இந்த சாதனத்திற்கான வழிசெலுத்தல் மொழியைத் தேர்ந்தெடுக்கவும்.",
  "language.saved": "மொழி விருப்பம் சேமிக்கப்பட்டது.",
  "language.failed": "மொழி விருப்பத்தைச் சேமிக்க முடியவில்லை.",
};

const gu: Dictionary = {
  "nav.overview": "ઝાંખી", "nav.orders": "ઓર્ડર", "nav.quotations": "ભાવપત્રક",
  "nav.calendar": "કૅલેન્ડર", "nav.production": "ઉત્પાદન", "nav.planning": "આયોજન",
  "nav.workforce": "કર્મચારી", "nav.machines": "મશીનો", "nav.quality": "ગુણવત્તા",
  "nav.customers": "ગ્રાહકો", "nav.inventory": "ઇન્વેન્ટરી", "nav.procurement": "ખરીદી",
  "nav.billing": "બિલિંગ", "nav.reports": "રિપોર્ટ", "nav.documents": "દસ્તાવેજો",
  "nav.support": "સહાય", "nav.platform": "પ્લેટફોર્મ", "nav.settings": "સેટિંગ્સ",
  "nav.notifications": "સૂચનાઓ",
  "group.workspace": "કાર્યક્ષેત્ર", "group.operations": "કામગીરી", "group.business": "વ્યવસાય",
  "group.insights": "આંતરદૃષ્ટિ", "group.system": "સિસ્ટમ",
  "common.search": "કાર્યક્ષેત્ર શોધો", "common.shortcuts": "શોર્ટકટ", "common.help": "સહાય અને ટૂર",
  "common.signOut": "સાઇન આઉટ", "common.loading": "લોડ થઈ રહ્યું છે…", "common.tryAgain": "ફરી પ્રયાસ કરો",
  "common.errorTitle": "કંઈક ખોટું થયું", "common.close": "બંધ કરો",
  "shortcut.powerUser": "પાવર વપરાશકર્તા", "shortcut.title": "કીબોર્ડ શોર્ટકટ",
  "shortcut.subtitle": "કીબોર્ડથી જ નેવિગેટ કરો.",
  "shortcut.goToPage": "પૃષ્ઠ પર જાઓ", "shortcut.pressG": "g દબાવો, પછી પૃષ્ઠ કી.",
  "language.title": "ભાષા", "language.description": "આ ઉપકરણ માટે નેવિગેશન ભાષા પસંદ કરો.",
  "language.saved": "ભાષા પસંદગી સાચવી.",
  "language.failed": "ભાષા પસંદગી સાચવી શકાઈ નહીં.",
};

const dictionaries: Record<Language, Dictionary> = { en, hi, ta, gu };

type I18nValue = {
  language: Language;
  setLanguage: (language: Language) => void;
  t: (key: string) => string;
};

const I18nContext = createContext<I18nValue>({ language: "en", setLanguage: () => undefined, t: (key) => en[key] ?? key });

export function isLanguage(value: unknown): value is Language {
  return value === "en" || value === "hi" || value === "ta" || value === "gu";
}

function initialLanguage(): Language {
  try {
    const stored = localStorage.getItem("sewio.locale");
    if (isLanguage(stored)) return stored;
    const browser = navigator.language.slice(0, 2);
    if (isLanguage(browser)) return browser;
  } catch { /* storage unavailable */ }
  return "en";
}

export function LanguageProvider({ children }: { children: ReactNode }) {
  const [language, setLanguageState] = useState<Language>(() => initialLanguage());

  useEffect(() => {
    document.documentElement.lang = language;
    try { localStorage.setItem("sewio.locale", language); } catch { /* storage unavailable */ }
  }, [language]);

  const value = useMemo<I18nValue>(() => ({
    language,
    setLanguage: setLanguageState,
    t: (key: string) => dictionaries[language][key] ?? en[key] ?? key,
  }), [language]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n() {
  return useContext(I18nContext);
}
