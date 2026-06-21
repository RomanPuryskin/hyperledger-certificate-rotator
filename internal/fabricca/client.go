package fabricca

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client — HTTP-клиент для Fabric CA
type Client struct {
	BaseURL       string
	User          string
	Password      string
	TLSSkipVerify bool
	httpClient    *http.Client
}

type enrollResponse struct {
	Success bool `json:"success"`
	Result  struct {
		Cert string `json:"Cert"`
	} `json:"result"`
	Errors []map[string]interface{} `json:"errors"`
}

func NewClient(url, user, password string, tlsSkipVerify bool) *Client {
	return &Client{
		BaseURL:       url,
		User:          user,
		Password:      password,
		TLSSkipVerify: tlsSkipVerify,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: tlsSkipVerify}, //nolint:gosec
			},
		},
	}
}

// создаёт RSA-2048 ключ
func GenerateCSR(commonName string) (csrPEM, keyPEM []byte, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, fmt.Errorf("generate key: %w", err)
	}

	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{
			CommonName:   commonName,
			Organization: []string{"Hyperledger"},
		},
	}, key)
	if err != nil {
		return nil, nil, fmt.Errorf("create CSR: %w", err)
	}

	csrPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	return csrPEM, keyPEM, nil
}

// doEnroll выполняет HTTP-запрос к Fabric CA
func (c *Client) doEnroll(endpoint string, csrPEM []byte) ([]byte, error) {
	body, _ := json.Marshal(map[string]string{
		"certificate_request": base64.StdEncoding.EncodeToString(csrPEM),
	})

	req, err := http.NewRequest(http.MethodPost, c.BaseURL+endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("CA returned %d: %s", resp.StatusCode, data)
	}

	var result enrollResponse
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if !result.Success {
		return nil, fmt.Errorf("CA error: %v", result.Errors)
	}

	certBytes, err := base64.StdEncoding.DecodeString(result.Result.Cert)
	if err != nil {
		return nil, fmt.Errorf("decode cert: %w", err)
	}
	return certBytes, nil
}

// Enroll получает первый сертификат
func (c *Client) Enroll(commonName string) (certPEM, keyPEM []byte, err error) {
	csrPEM, keyPEM, err := GenerateCSR(commonName)
	if err != nil {
		return nil, nil, err
	}
	certPEM, err = c.doEnroll("/api/v1/enroll", csrPEM)
	return certPEM, keyPEM, err
}

// ReEnroll обновляет существующий сертификат
func (c *Client) ReEnroll(existingCertPEM, existingKeyPEM []byte) (newCertPEM, newKeyPEM []byte, err error) {

	block, _ := pem.Decode(existingCertPEM)
	if block == nil {
		return nil, nil, fmt.Errorf("decode existing cert PEM failed")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse existing cert: %w", err)
	}

	csrPEM, newKeyPEM, err := GenerateCSR(cert.Subject.CommonName)
	if err != nil {
		return nil, nil, err
	}

	if tlsCert, err := tls.X509KeyPair(existingCertPEM, existingKeyPEM); err == nil {
		c.httpClient = &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					Certificates:       []tls.Certificate{tlsCert},
					InsecureSkipVerify: c.TLSSkipVerify, //nolint:gosec
				},
			},
		}
	}

	newCertPEM, err = c.doEnroll("/api/v1/reenroll", csrPEM)
	return newCertPEM, newKeyPEM, err
}

// ParseCertExpiry возвращает время истечения из PEM-сертификата
func ParseCertExpiry(certPEM []byte) (time.Time, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return time.Time{}, fmt.Errorf("failed to decode PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse certificate: %w", err)
	}
	return cert.NotAfter, nil
}
