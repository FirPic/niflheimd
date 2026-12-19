package deploy

// Names shared by the installer, the daemon and the embedded files. The files
// are static, so a test checks they agree.
const (
	ServiceUser  = "niflheim"
	UnitName     = "niflheimd.service"
	UdevRuleName = "99-niflheim-ipmi.rules"
	DropInName   = "sas-disks.conf"
	ModulesName  = "niflheimd.conf"
	BinaryPath   = "/usr/local/bin/niflheimd"
	ConfigDir    = "/etc/niflheimd"
	ConfigPath   = ConfigDir + "/config.yaml"
	RuntimeDir   = "/run/niflheimd"
)
