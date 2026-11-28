package main

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"time"
)

func main() {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   10 * time.Second,
	}

	url := "https://192.168.200.11:2001/health"
	fmt.Printf("Testing connection to %s...\n", url)
	
	resp, err := client.Get(url)
	if err != nil {
		fmt.Printf("Error connecting: %v\n", err)
		return
	}
	defer resp.Body.Close()

	fmt.Printf("Status: %s\n", resp.Status)
}
