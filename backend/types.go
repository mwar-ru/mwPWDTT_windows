package backend

// ConnectParams — параметры подключения из frontend.
type ConnectParams struct {
	PeerAddr          string   `json:"peerAddr"`                    // адрес:порт сервера
	Password          string   `json:"password"`                    // пароль подключения
	Hashes            []string `json:"hashes"`                      // хеши VK
	DeviceID          string   `json:"deviceId,omitempty"`          // ID устройства
	Workers           int      `json:"workers,omitempty"`           // воркеры (кратно 9)
	CaptchaMode       string   `json:"captchaMode,omitempty"`       // auto/rjs/wv
	ObfsMode          string   `json:"obfsMode,omitempty"`          // audio/video
	Fingerprint       string   `json:"fingerprint,omitempty"`       // chrome/android/ios/safari/firefox
	TurnTCP           bool     `json:"turnTcp,omitempty"`           // использовать TCP транспорт
	ProxyMode         bool     `json:"proxyMode,omitempty"`         // локальный SOCKS5-прокси (для mihomo)
	ProxyPort         int      `json:"proxyPort,omitempty"`         // порт SOCKS5 (по умолчанию 10808)
	StartMinimized    bool     `json:"startMinimized,omitempty"`    // запускать свёрнутым в трей
	Mode              string   `json:"mode,omitempty"`              // "" / "wdtt", "zapret" или "byedpi"
	ZapretDir         string   `json:"zapretDir,omitempty"`         // кастомная папка zapret (опционально)
	ZapretStrategy    string   `json:"zapretStrategy,omitempty"`    // имя .bat стратегии, напр. "general (ALT).bat"
	ByeDPIDir         string   `json:"byedpiDir,omitempty"`         // кастомная папка byedpi (опционально)
	ByeDPIStrategy    string   `json:"byedpiStrategy,omitempty"`    // ID выбранной стратегии ByeDPI
	ByeDPISNI         string   `json:"byedpiSni,omitempty"`         // выбранный SNI для {sni} в ByeDPI
	ByeDPISystemProxy *bool    `json:"byedpiSystemProxy,omitempty"` // включать ли системный прокси Windows (когда mihomo выключен)
}

// ZapretInfo — состояние внешней папки zapret-discord-youtube, версий и список доступных .bat стратегий.
type ZapretInfo struct {
	ResolvedDir        string   `json:"resolvedDir"`
	CustomDir          string   `json:"customDir"`
	Found              bool     `json:"found"`
	WinwsPath          string   `json:"winwsPath"`
	Strategies         []string `json:"strategies"`
	Selected           string   `json:"selected"`
	StrategySort       string   `json:"strategySort,omitempty"`
	SpeedTestTopN      int      `json:"speedTestTopN,omitempty"`
	InstalledVersion   string   `json:"installedVersion"`
	RecommendedVersion string   `json:"recommendedVersion"`
	LatestVersion      string   `json:"latestVersion,omitempty"`
	UpdateAvailable    bool     `json:"updateAvailable"`
	UpdateError        string   `json:"updateError,omitempty"`
	ReleasesURL        string   `json:"releasesUrl,omitempty"`
}

// ByeDPICustomStrategy — пользовательская стратегия ByeDPI, сохраняемая в config.json.
type ByeDPICustomStrategy struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"args"`
}

// ByeDPIStrategyPreset — пресет или пользовательская стратегия ByeDPI.
type ByeDPIStrategyPreset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Args    string `json:"args"`
	UsesSNI bool   `json:"usesSni"`
	Custom  bool   `json:"custom,omitempty"`
	Synced  bool   `json:"synced,omitempty"`
}

// ByeDPISNITestResult — результат проверки одного Fake SNI на конкретной стратегии ByeDPI.
type ByeDPISNITestResult struct {
	SNI          string `json:"sni"`
	PassedChecks int    `json:"passedChecks"`
	TotalChecks  int    `json:"totalChecks"`
	AvgPingMs    int    `json:"avgPingMs"`
	SuccessRate  int    `json:"successRate"`
	Strategy     string `json:"strategy,omitempty"`
	TestedAt     string `json:"testedAt,omitempty"`
	Best         bool   `json:"best,omitempty"`
}

// ByeDPISyncResult — результат ручной синхронизации стратегий и рекомендуемых SNI с репозиторием romanvht/ByeByeDPI.
type ByeDPISyncResult struct {
	AddedStrategies int        `json:"addedStrategies"`
	AddedSNIs       []string   `json:"addedSnis"`
	TotalStrategies int        `json:"totalStrategies"`
	TotalSNIs       int        `json:"totalSnis"`
	Info            ByeDPIInfo `json:"info"`
}

// ByeDPIInfo — состояние папки ByeDPI (ciadpi.exe), версий, списка стратегий и SNI.
type ByeDPIInfo struct {
	ResolvedDir        string                         `json:"resolvedDir"`
	CustomDir          string                         `json:"customDir"`
	Found              bool                           `json:"found"`
	CiadpiPath         string                         `json:"ciadpiPath"`
	Strategies         []ByeDPIStrategyPreset         `json:"strategies"`
	Selected           string                         `json:"selected"`
	SelectedName       string                         `json:"selectedName"`
	SelectedArgs       string                         `json:"selectedArgs"`
	EffectiveArgs      string                         `json:"effectiveArgs"`
	SNI                string                         `json:"sni"`
	SNIPresets         []string                       `json:"sniPresets"`
	StrategySort       string                         `json:"strategySort,omitempty"`
	SNISort            string                         `json:"sniSort,omitempty"`
	SpeedTestTopN      int                            `json:"speedTestTopN,omitempty"`
	SNITestSummaries   map[string]ByeDPISNITestResult `json:"sniTestSummaries,omitempty"`
	SystemProxy        bool                           `json:"systemProxy"`
	InstalledVersion   string                         `json:"installedVersion"`
	RecommendedVersion string                         `json:"recommendedVersion"`
	LatestVersion      string                         `json:"latestVersion,omitempty"`
	UpdateAvailable    bool                           `json:"updateAvailable"`
	UpdateError        string                         `json:"updateError,omitempty"`
	ReleasesURL        string                         `json:"releasesUrl,omitempty"`
}

// ZapretTargetCheckResult — результат проверки одной цели при тестировании стратегии Zapret / ByeDPI.
type ZapretTargetCheckResult struct {
	Name       string `json:"name"`
	URL        string `json:"url,omitempty"`
	PingTarget string `json:"pingTarget,omitempty"`
	IsURL      bool   `json:"isUrl"`
	HTTPStatus string `json:"httpStatus,omitempty"` // OK, ERR, SSL, UNSUP
	TLS12      string `json:"tls12,omitempty"`      // OK, ERR, SSL, UNSUP
	TLS13      string `json:"tls13,omitempty"`      // OK, ERR, SSL, UNSUP
	PingMs     int    `json:"pingMs"`               // -1 при таймауте
	PingText   string `json:"pingText"`             // "34 мс" или "Таймаут"
	Passed     int    `json:"passed"`
	Total      int    `json:"total"`
}

// ZapretStrategySummary — краткая сводка теста стратегии для отображения в списке выбора.
type ZapretStrategySummary struct {
	Strategy     string  `json:"strategy"`
	PassedChecks int     `json:"passedChecks"`
	TotalChecks  int     `json:"totalChecks"`
	HttpOK       int     `json:"httpOk"`
	HttpErr      int     `json:"httpErr"`
	HttpUnsup    int     `json:"httpUnsup"`
	PingOK       int     `json:"pingOk"`
	PingFail     int     `json:"pingFail"`
	AvgPingMs    int     `json:"avgPingMs"`
	SuccessRate  int     `json:"successRate"` // 0..100
	SpeedMbps    float64 `json:"speedMbps,omitempty"`
	TestedAt     string  `json:"testedAt"`
	TestedSNI    string  `json:"testedSni,omitempty"`
	Best         bool    `json:"best,omitempty"`
}

// ZapretStrategyTestReport — полный отчёт тестирования одной стратегии Zapret / ByeDPI.
type ZapretStrategyTestReport struct {
	Strategy   string                    `json:"strategy"`
	Summary    ZapretStrategySummary     `json:"summary"`
	Targets    []ZapretTargetCheckResult `json:"targets"`
	TestedSNI  string                    `json:"testedSni,omitempty"`
	SNIResults []ByeDPISNITestResult     `json:"sniResults,omitempty"`
	Error      string                    `json:"error,omitempty"`
}

// ZapretTestProgress — событие прогресса тестирования стратегий.
type ZapretTestProgress struct {
	Running         bool                      `json:"running"`
	CurrentStrategy string                    `json:"currentStrategy"`
	CurrentIndex    int                       `json:"currentIndex"`
	TotalStrategies int                       `json:"totalStrategies"`
	Phase           string                    `json:"phase"`
	LastReport      *ZapretStrategyTestReport `json:"lastReport,omitempty"`
}

// ProfileData — данные сервера, хранятся в ~/.config/pwdtt/servers/<name>.json.
type ProfileData struct {
	PeerAddr string   `json:"peer"`              // адрес:порт VPS сервера
	Password string   `json:"password"`          // пароль подключения
	Hashes   []string `json:"hashes"`            // хеши VK-звонков
	Workers  int      `json:"workers,omitempty"` // воркеры (кратно 9)
	Listen   string   `json:"listen"`            // локальный адрес (по умолчанию 127.0.0.1:9000)
	TurnHost string   `json:"turn"`              // переопределение IP TURN
	TurnPort string   `json:"port"`              // переопределение порта TURN
	DeviceID string   `json:"device_id"`         // уникальный ID устройства
	TurnTCP  bool     `json:"turn_tcp"`          // использовать TCP транспорт
}

// AppSettings — настройки приложения, хранятся в ~/.config/pwdtt/config.json.
type AppSettings struct {
	AutoStart              bool                                `json:"autoStart"`                        // автозапуск при старте системы
	ObfsMode               string                              `json:"obfsMode"`                         // audio/video
	ObfsAccepted           bool                                `json:"obfsAccepted"`                     // пользователь принял предупреждение об обфускации
	TurnTCP                bool                                `json:"turnTcp"`                          // использовать TCP транспорт
	ProxyMode              bool                                `json:"proxyMode,omitempty"`              // локальный SOCKS5-прокси (для mihomo)
	ProxyPort              int                                 `json:"proxyPort,omitempty"`              // порт SOCKS5
	StartMinimized         bool                                `json:"startMinimized,omitempty"`         // запускать свёрнутым в трей
	ZapretDir              string                              `json:"zapretDir,omitempty"`              // кастомный путь к папке zapret
	ZapretStrategy         string                              `json:"zapretStrategy,omitempty"`         // выбранная .bat стратегия zapret
	ZapretStrategySort     string                              `json:"zapretStrategySort,omitempty"`     // сортировка стратегий Zapret: default | alpha | test
	ZapretSpeedTestTopN    int                                 `json:"zapretSpeedTestTopN,omitempty"`    // число лучших стратегий Zapret для проверки скорости (по умолчанию 5)
	ZapretTestSummaries    map[string]ZapretStrategySummary    `json:"zapretTestSummaries,omitempty"`    // последние сводки тестов стратегий Zapret
	ZapretTestReports      map[string]ZapretStrategyTestReport `json:"zapretTestReports,omitempty"`      // полные отчёты последних тестов стратегий Zapret
	ByeDPIDir              string                              `json:"byedpiDir,omitempty"`              // кастомный путь к папке byedpi (ciadpi.exe)
	ByeDPIStrategy         string                              `json:"byedpiStrategy,omitempty"`         // ID выбранной стратегии ByeDPI
	ByeDPIStrategySort     string                              `json:"byedpiStrategySort,omitempty"`     // сортировка стратегий ByeDPI: default | alpha | test
	ByeDPISpeedTestTopN    int                                 `json:"byedpiSpeedTestTopN,omitempty"`    // число лучших стратегий ByeDPI для проверки скорости (по умолчанию 5)
	ByeDPISNI              string                              `json:"byedpiSni,omitempty"`              // выбранный SNI для {sni} в ByeDPI
	ByeDPISNISort          string                              `json:"byedpiSniSort,omitempty"`          // сортировка списка SNI: default | alpha | test
	ByeDPICustomSNIs       []string                            `json:"byedpiCustomSnis,omitempty"`       // добавленные пользователем и синхронизированные SNI
	ByeDPIRemovedSNIs      []string                            `json:"byedpiRemovedSnis,omitempty"`      // скрытые/удалённые из списка дефолтные SNI
	ByeDPICustomStrategies []ByeDPICustomStrategy              `json:"byedpiCustomStrategies,omitempty"` // пользовательские стратегии ByeDPI
	ByeDPISyncedStrategies []ByeDPICustomStrategy              `json:"byedpiSyncedStrategies,omitempty"` // синхронизированные из ByeByeDPI новые стратегии
	ByeDPISystemProxy      *bool                               `json:"byedpiSystemProxy,omitempty"`      // системный прокси Windows в обычном режиме (по умолчанию true)
	ByeDPITestSummaries    map[string]ZapretStrategySummary    `json:"byedpiTestSummaries,omitempty"`    // последние сводки тестов стратегий ByeDPI
	ByeDPITestReports      map[string]ZapretStrategyTestReport `json:"byedpiTestReports,omitempty"`      // полные отчёты последних тестов стратегий ByeDPI
	ByeDPISNITestSummaries map[string]ByeDPISNITestResult      `json:"byedpiSniTestSummaries,omitempty"` // последние результаты тестов по доменам Fake SNI
	WindowWidth            int                                 `json:"windowWidth,omitempty"`            // сохранённая ширина окна
	WindowHeight           int                                 `json:"windowHeight,omitempty"`           // сохранённая высота окна
	WindowMaximised        bool                                `json:"windowMaximised,omitempty"`        // было ли окно развёрнуто на весь экран
	LastRunningVersion     string                              `json:"lastRunningVersion,omitempty"`     // последняя запущенная версия для детекта обновления
	PostUpdateShowNotes    bool                                `json:"postUpdateShowNotes,omitempty"`    // показать окно описания после автообновления
	PostUpdateNotesBody    string                              `json:"postUpdateNotesBody,omitempty"`    // кэшированный текст описания обновления
}

// TrayState — актуальное состояние приложения для синхронизации контекстного меню трея.
type TrayState struct {
	TunnelState       string `json:"tunnelState"`
	ProxyMode         bool   `json:"proxyMode"`
	ProxyPort         int    `json:"proxyPort"`
	ProxyClientActive bool   `json:"proxyClientActive,omitempty"`
	SplitEnabled      bool   `json:"splitEnabled"`
	SplitSupported    bool   `json:"splitSupported"`
}
