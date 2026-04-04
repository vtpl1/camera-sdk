package camera

import "strings"

// NormalizeVendor maps a manufacturer string to a canonical lowercase vendor name.
func NormalizeVendor(manufacturer string) string {
	m := strings.ToLower(manufacturer)
	switch {
	case strings.Contains(m, "hikvision") || strings.Contains(m, "hikdigital"):
		return "hikvision"
	case strings.Contains(m, "dahua") || strings.Contains(m, "amcrest"):
		return "dahua"
	case strings.Contains(m, "axis"):
		return "axis"
	case strings.Contains(m, "reolink"):
		return "reolink"
	case strings.Contains(m, "hanwha") || strings.Contains(m, "samsung"):
		return "hanwha"
	case strings.Contains(m, "bosch"):
		return "bosch"
	case strings.Contains(m, "vivotek"):
		return "vivotek"
	case strings.Contains(m, "uniview") || strings.Contains(m, "unv"):
		return "uniview"
	case strings.Contains(m, "i-pro") || strings.Contains(m, "ipro") || strings.Contains(m, "panasonic"):
		return "ipro"
	}
	return ""
}

// ResolveVendor maps a manufacturer string to a VendorType.
// Falls back to VendorONVIF for unrecognized manufacturers.
func ResolveVendor(manufacturer string) VendorType {
	switch NormalizeVendor(manufacturer) {
	case "hikvision":
		return VendorHikvision
	case "dahua":
		return VendorDahua
	case "axis":
		return VendorAxis
	case "reolink":
		return VendorReolink
	case "vivotek":
		return VendorVivotek
	default:
		return VendorONVIF
	}
}

// LookupMACVendor identifies the vendor from a MAC address OUI prefix.
func LookupMACVendor(mac string) string {
	mac = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(mac, ":", ""), "-", ""))
	if len(mac) < 6 {
		return ""
	}
	oui := mac[:6]

	ouiMap := map[string]string{
		// Hikvision
		"C0568D": "hikvision", "546C0E": "hikvision", "A0E0AF": "hikvision",
		"640980": "hikvision", "44476B": "hikvision", "BCAD28": "hikvision",
		// Dahua
		"3C2AF4": "dahua", "4C11BF": "dahua", "A0BD1D": "dahua",
		"E0F847": "dahua", "B0C128": "dahua",
		// Axis
		"ACCC8E": "axis", "0040D2": "axis", "B8A44F": "axis",
		// Reolink
		"EC71DB": "reolink",
		// Hanwha (Samsung Techwin)
		"00098B": "hanwha", "002512": "hanwha",
		// Bosch
		"0007F9": "bosch", "002481": "bosch",
		// Vivotek
		"00022D": "vivotek",
		// Uniview
		"2418B1": "uniview",
		// i-PRO (Panasonic)
		"D42DC5": "ipro", "0080F0": "ipro", "001267": "ipro",
	}

	return ouiMap[oui]
}
