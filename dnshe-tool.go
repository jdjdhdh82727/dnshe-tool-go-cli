
package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	version = "1.0.0"
	apiBase = "https://api005.dnshe.com/index.php?m=domain_hub"
)

type Config struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
	DDNSToken string `json:"ddnsToken,omitempty"`
}

var (
	configDir  = filepath.Join(homeDir(), ".config", "dnshe-tool")
	configFile = filepath.Join(configDir, "config.json")
	reader     = bufio.NewReader(os.Stdin)

	rootCmd = &cobra.Command{
		Use:           "dnshe-tool",
		Short:         "DNSHE Domain Hub API CLI",
		Version:       version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
)

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

func prompt(message string) string {
	fmt.Print(message)
	value, _ := reader.ReadString('\n')
	return strings.TrimSpace(value)
}

func loadConfig() Config {
	var config Config
	data, err := os.ReadFile(configFile)
	if err == nil {
		_ = json.Unmarshal(data, &config)
	}
	return config
}

func saveConfig(config Config) error {
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(configFile, data, 0600); err != nil {
		return err
	}

	return os.Chmod(configFile, 0600)
}

func getCredentials() (map[string]string, error) {
	config := loadConfig()

	key := os.Getenv("DNSHE_API_KEY")
	secret := os.Getenv("DNSHE_API_SECRET")

	if key == "" {
		key = config.APIKey
	}
	if secret == "" {
		secret = config.APISecret
	}

	if key == "" || secret == "" {
		return nil, errors.New("not logged in. Run: dnshe-tool auth login")
	}

	return map[string]string{
		"X-API-Key":    key,
		"X-API-Secret": secret,
	}, nil
}

func request(endpoint, action, method string,
	params map[string]string, body any,
	authenticated bool, extraHeaders map[string]string) error {

	u, err := url.Parse(apiBase)
	if err != nil {
		return err
	}

	query := u.Query()
	query.Set("endpoint", endpoint)

	if action != "" {
		query.Set("action", action)
	}

	for key, value := range params {
		if value != "" {
			query.Set(key, value)
		}
	}

	u.RawQuery = query.Encode()

	var requestBody io.Reader

	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		requestBody = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, u.String(), requestBody)
	if err != nil {
		return err
	}

	req.Header.Set("Accept", "application/json")

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if authenticated {
		headers, err := getCredentials()
		if err != nil {
			return err
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
	}

	for key, value := range extraHeaders {
		req.Header.Set(key, value)
	}

	client := &http.Client{
		Timeout: 45 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("connection error: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	var result any
	if json.Unmarshal(data, &result) == nil {
		output, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(output))
	} else {
		fmt.Println(string(data))
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(data))
	}

	return nil
}

func jsonBody(data string) (any, error) {
	if data == "" {
		return nil, nil
	}

	var result any
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, errors.New("--data must contain valid JSON")
	}
	return result, nil
}

func confirm(message string) bool {
	return strings.EqualFold(prompt(message+" (yes/no): "), "yes")
}

func addAuthCommands() {
	auth := &cobra.Command{Use: "auth", Short: "Authentication"}

	auth.AddCommand(&cobra.Command{
		Use: "login",
		RunE: func(cmd *cobra.Command, args []string) error {
			config := loadConfig()

			key := os.Getenv("DNSHE_API_KEY")
			if key == "" {
				key = prompt("DNSHE API Key: ")
			}

			secret := os.Getenv("DNSHE_API_SECRET")
			if secret == "" {
				secret = prompt("DNSHE API Secret: ")
			}

			token := os.Getenv("DNSHE_DDNS_TOKEN")
			if token == "" {
				token = prompt("DNSHE DDNS Token (optional): ")
			}

			if key == "" || secret == "" {
				return errors.New("API key and secret are required")
			}

			config.APIKey = key
			config.APISecret = secret
			config.DDNSToken = token

			if err := saveConfig(config); err != nil {
				return err
			}

			fmt.Println("DNSHE credentials saved.")
			return nil
		},
	})

	auth.AddCommand(&cobra.Command{
		Use: "status",
		Run: func(cmd *cobra.Command, args []string) {
			config := loadConfig()
			fmt.Println("DNSHE Authentication")
			fmt.Println("API Key:", config.APIKey != "" || os.Getenv("DNSHE_API_KEY") != "")
			fmt.Println("API Secret:", config.APISecret != "" || os.Getenv("DNSHE_API_SECRET") != "")
			fmt.Println("DDNS Token:", config.DDNSToken != "" || os.Getenv("DNSHE_DDNS_TOKEN") != "")
		},
	})

	auth.AddCommand(&cobra.Command{
		Use: "logout",
		RunE: func(cmd *cobra.Command, args []string) error {
			err := os.Remove(configFile)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			fmt.Println("Logged out.")
			return nil
		},
	})

	rootCmd.AddCommand(auth)
}

func addDomainCommands() {
	domains := &cobra.Command{Use: "domains", Short: "Manage subdomains"}

	list := &cobra.Command{
		Use: "list",
		RunE: func(cmd *cobra.Command, args []string) error {
			params := map[string]string{}

			for _, key := range []string{
				"search", "rootdomain", "status",
				"sort-by", "sort-dir", "per-page",
				"cursor-id", "fields",
			} {
				value, _ := cmd.Flags().GetString(key)
				if value != "" {
					params[strings.ReplaceAll(key, "-", "_")] = value
				}
			}

			return request("subdomains", "list", "GET", params, nil, true, nil)
		},
	}

	for _, key := range []string{
		"search", "rootdomain", "status", "sort-by",
		"sort-dir", "per-page", "cursor-id", "fields",
	} {
		list.Flags().String(key, "", key)
	}
	domains.AddCommand(list)

	create := &cobra.Command{
		Use: "create",
		RunE: func(cmd *cobra.Command, args []string) error {
			subdomain, _ := cmd.Flags().GetString("subdomain")
			domain, _ := cmd.Flags().GetString("domain")

			if subdomain == "" {
				subdomain = prompt("Subdomain: ")
			}
			if domain == "" {
				domain = prompt("Root domain: ")
			}

			return request("subdomains", "create", "POST", nil,
				map[string]string{
					"subdomain": subdomain,
					"domain": domain,
				}, true, nil)
		},
	}
	create.Flags().String("subdomain", "", "Subdomain")
	create.Flags().String("domain", "", "Root domain")
	domains.AddCommand(create)

	get := &cobra.Command{
		Use: "get",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			return request("subdomains", "get", "GET",
				map[string]string{"subdomain_id": id}, nil, true, nil)
		},
	}
	get.Flags().String("id", "", "Subdomain ID")
	_ = get.MarkFlagRequired("id")
	domains.AddCommand(get)

	renew := &cobra.Command{
		Use: "renew",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			return request("subdomains", "renew", "POST", nil,
				map[string]string{"subdomain_id": id}, true, nil)
		},
	}
	renew.Flags().String("id", "", "Subdomain ID")
	_ = renew.MarkFlagRequired("id")
	domains.AddCommand(renew)

	deleteCmd := &cobra.Command{
		Use: "delete",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			yes, _ := cmd.Flags().GetBool("yes")

			if !yes && !confirm("Delete subdomain "+id+"?") {
				return nil
			}

			return request("subdomains", "delete", "POST", nil,
				map[string]string{"subdomain_id": id}, true, nil)
		},
	}
	deleteCmd.Flags().String("id", "", "Subdomain ID")
	deleteCmd.Flags().Bool("yes", false, "Skip confirmation")
	_ = deleteCmd.MarkFlagRequired("id")
	domains.AddCommand(deleteCmd)

	rootCmd.AddCommand(domains)
}

func addDNSCommands() {
	dns := &cobra.Command{Use: "dns", Short: "Manage DNS records"}

	list := &cobra.Command{
		Use: "list",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			return request("dns_records", "list", "GET",
				map[string]string{"subdomain_id": id}, nil, true, nil)
		},
	}
	list.Flags().String("id", "", "Subdomain ID")
	_ = list.MarkFlagRequired("id")
	dns.AddCommand(list)

	for _, operation := range []string{"create", "update"} {
		op := operation
		command := &cobra.Command{
			Use: op,
			RunE: func(cmd *cobra.Command, args []string) error {
				data, _ := cmd.Flags().GetString("data")
				var body any

				if data != "" {
					var err error
					body, err = jsonBody(data)
					if err != nil {
						return err
					}
				} else if op == "create" {
					body = map[string]any{
						"subdomain_id": prompt("Subdomain ID: "),
						"type": prompt("Record type: "),
						"name": prompt("Record name: "),
						"content": prompt("Record content: "),
					}
				} else {
					ttl := prompt("TTL (default 600): ")
					if ttl == "" {
						ttl = "600"
					}
					ttlValue, err := strconv.Atoi(ttl)
					if err != nil {
						return errors.New("invalid TTL")
					}
					body = map[string]any{
						"id": prompt("Record ID: "),
						"type": prompt("Record type: "),
						"content": prompt("Record content: "),
						"ttl": ttlValue,
					}
				}

				action := "create"
				if op == "update" {
					action = "modify"
				}
				return request("dns_records", action, "POST", nil, body, true, nil)
			},
		}
		command.Flags().String("data", "", "JSON request body")
		dns.AddCommand(command)
	}

	deleteCmd := &cobra.Command{
		Use: "delete",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			recordID, _ := cmd.Flags().GetString("record-id")
			yes, _ := cmd.Flags().GetBool("yes")

			body := map[string]string{}
			if id != "" {
				body["id"] = id
			} else if recordID != "" {
				body["record_id"] = recordID
			} else {
				return errors.New("provide --id or --record-id")
			}

			if !yes && !confirm("Delete DNS record?") {
				return nil
			}

			return request("dns_records", "delete", "POST", nil, body, true, nil)
		},
	}
	deleteCmd.Flags().String("id", "", "Record ID")
	deleteCmd.Flags().String("record-id", "", "Provider record ID")
	deleteCmd.Flags().Bool("yes", false, "Skip confirmation")
	dns.AddCommand(deleteCmd)

	rootCmd.AddCommand(dns)
}

func addDDNSCommands() {
	ddns := &cobra.Command{Use: "ddns", Short: "Dynamic DNS"}

	update := &cobra.Command{
		Use: "update",
		RunE: func(cmd *cobra.Command, args []string) error {
			config := loadConfig()
			token := os.Getenv("DNSHE_DDNS_TOKEN")
			if token == "" {
				token = config.DDNSToken
			}
			if token == "" {
				return errors.New("missing DNSHE DDNS token")
			}

			ip, _ := cmd.Flags().GetString("ip")
			headers := map[string]string{}
			var body any

			if ip != "" {
				headers["X-DDNS-Token"] = token
				body = map[string]string{"ip": ip}
			} else {
				headers["Authorization"] = "Bearer " + token
			}

			return request("ddns", "update", "POST", nil, body, false, headers)
		},
	}
	update.Flags().String("ip", "", "IP address")
	ddns.AddCommand(update)
	rootCmd.AddCommand(ddns)
}

func addKeyCommands() {
	keys := &cobra.Command{Use: "keys", Short: "Manage API keys"}

	keys.AddCommand(&cobra.Command{
		Use: "list",
		RunE: func(cmd *cobra.Command, args []string) error {
			return request("keys", "list", "GET", nil, nil, true, nil)
		},
	})

	create := &cobra.Command{
		Use: "create",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, _ := cmd.Flags().GetString("name")
			whitelist, _ := cmd.Flags().GetString("whitelist")

			if name == "" {
				name = prompt("Key name: ")
			}

			return request("keys", "create", "POST", nil,
				map[string]string{
					"key_name": name,
					"ip_whitelist": whitelist,
				}, true, nil)
		},
	}
	create.Flags().String("name", "", "Key name")
	create.Flags().String("whitelist", "", "IP whitelist")
	keys.AddCommand(create)

	for _, operation := range []string{"regenerate", "delete"} {
		op := operation
		command := &cobra.Command{
			Use: op,
			RunE: func(cmd *cobra.Command, args []string) error {
				id, _ := cmd.Flags().GetString("id")
				yes, _ := cmd.Flags().GetBool("yes")

				if op == "delete" && !yes && !confirm("Delete API key?") {
					return nil
				}

				return request("keys", op, "POST", nil,
					map[string]string{"key_id": id}, true, nil)
			},
		}
		command.Flags().String("id", "", "Key ID")
		command.Flags().Bool("yes", false, "Skip confirmation")
		_ = command.MarkFlagRequired("id")
		keys.AddCommand(command)
	}

	rootCmd.AddCommand(keys)
}

// Exact domain-gifts command implementation requested.
func addGiftCommands() {
	gifts := &cobra.Command{
		Use:   "domain-gifts",
		Short: "Manage domain gifts",
	}

	list := &cobra.Command{
		Use: "list",
		RunE: func(cmd *cobra.Command, args []string) error {
			return request("gifts", "list", "GET", nil, nil, true, nil)
		},
	}

	initiate := &cobra.Command{
		Use: "initiate",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			return request("gifts", "initiate", "POST", nil,
				map[string]string{"subdomain_id": id}, true, nil)
		},
	}
	initiate.Flags().String("id", "", "Subdomain ID")
	_ = initiate.MarkFlagRequired("id")

	accept := &cobra.Command{
		Use: "accept",
		RunE: func(cmd *cobra.Command, args []string) error {
			code, _ := cmd.Flags().GetString("code")
			if code == "" {
				code = prompt("Gift code: ")
			}
			return request("gifts", "accept", "POST", nil,
				map[string]string{"code": code}, true, nil)
		},
	}
	accept.Flags().String("code", "", "Gift code")

	cancel := &cobra.Command{
		Use: "cancel",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, _ := cmd.Flags().GetString("id")
			return request("gifts", "cancel", "POST", nil,
				map[string]string{"gift_id": id}, true, nil)
		},
	}
	cancel.Flags().String("id", "", "Gift ID")
	_ = cancel.MarkFlagRequired("id")

	gifts.AddCommand(list, initiate, accept, cancel)
	rootCmd.AddCommand(gifts)
}

func addOtherCommands() {
	rootCmd.AddCommand(&cobra.Command{
		Use: "quota",
		Short: "Show account quota",
		RunE: func(cmd *cobra.Command, args []string) error {
			return request("quota", "", "GET", nil, nil, true, nil)
		},
	})

	whois := &cobra.Command{
		Use: "whois",
		Short: "Look up domain WHOIS information",
		RunE: func(cmd *cobra.Command, args []string) error {
			domain, _ := cmd.Flags().GetString("domain")
			return request("whois", "", "GET",
				map[string]string{"domain": domain}, nil, false, nil)
		},
	}
	whois.Flags().String("domain", "", "Domain name")
	_ = whois.MarkFlagRequired("domain")
	rootCmd.AddCommand(whois)

	rootCmd.AddCommand(&cobra.Command{
		Use: "gnu",
		Short: "Show CLI environment information",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("DNSHE Tool:", version)
			fmt.Println("API Base:", apiBase)
			fmt.Println("Option Parser: Cobra (Go)")
			fmt.Println("Go Version:", runtime.Version())
			fmt.Println("GOOS:", runtime.GOOS)
			fmt.Println("GOARCH:", runtime.GOARCH)
			fmt.Println("Shell:", os.Getenv("SHELL"))
			fmt.Println("TERMUX_VERSION:", os.Getenv("TERMUX_VERSION"))
			fmt.Println("Config:", configDir)
		},
	})
}

func main() {
	addAuthCommands()
	addDomainCommands()
	addDNSCommands()
	addDDNSCommands()
	addKeyCommands()
	addGiftCommands()
	addOtherCommands()

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "\nDNSHE Error:", err)
		os.Exit(1)
	}
}

