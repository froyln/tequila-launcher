package lang

import "golang.org/x/sys/windows"

// System is the code of the language that the system is set to.
func System() string {
	list, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(list) == 0 {
		return "en"
	}
	return Match(list[0])
}
