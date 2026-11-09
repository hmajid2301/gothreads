package service

import "fmt"

func imageProxyURL(key string) string {
	return fmt.Sprintf("/images/%s", key)
}

func imageProxyURLOrEmpty(key string) string {
	if key == "" {
		return ""
	}
	return imageProxyURL(key)
}
