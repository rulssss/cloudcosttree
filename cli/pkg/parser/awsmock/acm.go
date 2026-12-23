package awsmock

import (
	"fmt"
	"net/http"
)

// handleACM answers what data "aws_acm_certificate" sends: ListCertificates
// (every certificate, filtered on the client by domain and type),
// DescribeCertificate and GetCertificate. ListCertificates returns one
// certificate per domain the configuration names (LookupPolicy), with the
// status and key algorithm the request asks for, so each lookup matches
// exactly one. GetCertificate returns no body: the caller blocks ACM when
// the configuration reads the certificate or chain.
func (s *Server) handleACM(w http.ResponseWriter, r *http.Request) {
	region := requestRegion(r)
	if region == "" || s.lookupBlocked(KindACMCertificate) {
		jsonUnrecognizedClient(w)
		return
	}
	switch r.Header.Get("X-Amz-Target") {
	case "CertificateManager.ListCertificates":
		var req struct {
			CertificateStatuses []string `json:"CertificateStatuses"`
			Includes            struct {
				KeyTypes []string `json:"keyTypes"`
			} `json:"Includes"`
			NextToken string `json:"NextToken"`
		}
		if !readJSON(r, &req) || req.NextToken != "" {
			jsonUnrecognizedClient(w)
			return
		}
		status, keyType := "ISSUED", "RSA_2048"
		if len(req.CertificateStatuses) > 0 {
			status = req.CertificateStatuses[0]
		}
		if len(req.Includes.KeyTypes) > 0 {
			keyType = req.Includes.KeyTypes[0]
		}
		list := []map[string]interface{}{}
		for _, c := range s.lookups().ACMCertificates {
			list = append(list, acmCertificate(region, c, status, keyType))
		}
		writeJSON(w, map[string]interface{}{"CertificateSummaryList": list})
	case "CertificateManager.DescribeCertificate", "CertificateManager.ListTagsForCertificate":
		var req struct {
			CertificateArn string `json:"CertificateArn"`
		}
		if !readJSON(r, &req) {
			jsonUnrecognizedClient(w)
			return
		}
		cert, domain, ok := s.acmCertificateByARN(region, req.CertificateArn)
		if !ok {
			jsonUnrecognizedClient(w)
			return
		}
		// The provider lists a certificate's tags for the data source's
		// tags attribute: a stand-in has none.
		if r.Header.Get("X-Amz-Target") == "CertificateManager.ListTagsForCertificate" {
			writeJSON(w, map[string]interface{}{"Tags": []interface{}{}})
			return
		}
		s.record(Answer{Kind: KindACMCertificate, Region: region, Detail: domain})
		writeJSON(w, map[string]interface{}{"Certificate": cert})
	case "CertificateManager.GetCertificate":
		writeJSON(w, map[string]interface{}{})
	default:
		jsonUnrecognizedClient(w)
	}
}

// acmCertificateByARN finds a stand-in again by its ARN. The status and
// key type ride in the ARN's seed, so it is looked up among every
// certificate ListCertificates could have returned.
func (s *Server) acmCertificateByARN(region, arn string) (map[string]interface{}, string, bool) {
	for _, c := range s.lookups().ACMCertificates {
		for _, status := range acmStatuses {
			for _, keyType := range acmKeyTypes {
				cert := acmCertificate(region, c, status, keyType)
				if cert["CertificateArn"] == arn {
					return cert, c.Domain, true
				}
			}
		}
	}
	return nil, "", false
}

// acmStatuses and acmKeyTypes are ACM's CertificateStatus and
// KeyAlgorithm values.
var (
	acmStatuses = []string{"PENDING_VALIDATION", "ISSUED", "INACTIVE", "EXPIRED", "VALIDATION_TIMED_OUT", "REVOKED", "FAILED"}
	acmKeyTypes = []string{"RSA_1024", "RSA_2048", "RSA_3072", "RSA_4096", "EC_prime256v1", "EC_secp384r1", "EC_secp521r1"}
)

// acmCertificate is the stand-in certificate for one lookup, as both a
// CertificateSummary and a CertificateDetail (the shared fields).
func acmCertificate(region string, c ACMCertificate, status, keyType string) map[string]interface{} {
	typ := c.Type
	if typ == "" {
		typ = "AMAZON_ISSUED"
	}
	id := standInUUID(region + "|acm|" + c.Domain + "|" + typ + "|" + status + "|" + keyType)
	cert := map[string]interface{}{
		"CertificateArn":          fmt.Sprintf("arn:%s:acm:%s:%s:certificate/%s", partition(region), region, AccountID, id),
		"DomainName":              c.Domain,
		"SubjectAlternativeNames": []string{c.Domain},
		"Status":                  status,
		"Type":                    typ,
		"KeyAlgorithm":            keyType,
		"CreatedAt":               standInTime,
		"NotBefore":               standInTime,
		"NotAfter":                standInTime + 395*86400,
		"InUse":                   true,
	}
	if typ == "IMPORTED" {
		cert["ImportedAt"] = standInTime
	} else {
		cert["IssuedAt"] = standInTime
	}
	return cert
}
