package awsmock

import (
	"fmt"
	"net/http"
	"strings"
)

// handleKMS answers DescribeKey (data "aws_kms_key", and the second call of
// data "aws_kms_alias") and ListAliases (data "aws_kms_alias", which lists
// every alias and keeps the one it names: answered with the aliases the
// configuration names). Everything else (Encrypt, Decrypt, GetPublicKey,
// ...) gets the throwaway-keys rejection.
func (s *Server) handleKMS(w http.ResponseWriter, r *http.Request) {
	region := requestRegion(r)
	if region == "" {
		jsonUnrecognizedClient(w)
		return
	}
	switch r.Header.Get("X-Amz-Target") {
	case "TrentService.DescribeKey":
		var req struct {
			KeyId string `json:"KeyId"`
		}
		if !readJSON(r, &req) || req.KeyId == "" || s.lookupBlocked(KindKMSKey) {
			jsonUnrecognizedClient(w)
			return
		}
		meta := kmsKeyMetadata(region, req.KeyId)
		if alias := kmsAliasName(req.KeyId); alias != "" && contains(s.lookups().KMSAliases, alias) {
			s.record(Answer{Kind: KindKMSAlias, Region: region, Detail: alias})
		} else {
			s.record(Answer{Kind: KindKMSKey, Region: region, Detail: req.KeyId})
		}
		writeJSON(w, map[string]interface{}{"KeyMetadata": meta})
	case "TrentService.ListAliases":
		if s.lookupBlocked(KindKMSAlias) {
			jsonUnrecognizedClient(w)
			return
		}
		var req struct {
			KeyId string `json:"KeyId"`
		}
		// A ListAliases for one key (KeyId set) is not what data
		// "aws_kms_alias" sends.
		if !readJSON(r, &req) || req.KeyId != "" {
			jsonUnrecognizedClient(w)
			return
		}
		aliases := []map[string]interface{}{}
		for _, name := range s.lookups().KMSAliases {
			meta := kmsKeyMetadata(region, name)
			aliases = append(aliases, map[string]interface{}{
				"AliasName":    name,
				"AliasArn":     fmt.Sprintf("arn:%s:kms:%s:%s:%s", partition(region), region, AccountID, name),
				"TargetKeyId":  meta["KeyId"],
				"CreationDate": standInTime,
			})
		}
		writeJSON(w, map[string]interface{}{"Aliases": aliases, "Truncated": false})
	default:
		jsonUnrecognizedClient(w)
	}
}

// kmsAliasName is the alias name of a KeyId given as an alias name or
// alias ARN, "" for a key ID or key ARN.
func kmsAliasName(keyID string) string {
	if strings.HasPrefix(keyID, "alias/") {
		return keyID
	}
	if strings.HasPrefix(keyID, "arn:") {
		if i := strings.Index(keyID, ":alias/"); i != -1 {
			return keyID[i+1:]
		}
	}
	return ""
}

// kmsKeyMetadata is the stand-in KeyMetadata for a DescribeKey KeyId (a
// key ID, key ARN, alias name or alias ARN): the key ID and ARN the
// request names, or a stable stand-in derived from the alias. An
// enabled, single-Region, symmetric customer key unless the alias is one
// of AWS's own (alias/aws/...).
func kmsKeyMetadata(region, keyID string) map[string]interface{} {
	account, id := AccountID, ""
	switch {
	case strings.HasPrefix(keyID, "arn:") && strings.Contains(keyID, ":key/"):
		parts := strings.SplitN(keyID, ":", 6)
		if len(parts) == 6 {
			region, account = parts[3], parts[4]
			id = strings.TrimPrefix(parts[5], "key/")
		}
	case kmsAliasName(keyID) != "":
		if strings.HasPrefix(keyID, "arn:") {
			if parts := strings.SplitN(keyID, ":", 6); len(parts) == 6 {
				region, account = parts[3], parts[4]
			}
		}
		id = standInUUID(region + "|kms|" + kmsAliasName(keyID))
	default:
		id = keyID
	}
	manager := "CUSTOMER"
	if strings.HasPrefix(kmsAliasName(keyID), "alias/aws/") {
		manager = "AWS"
	}
	return map[string]interface{}{
		"AWSAccountId":          account,
		"Arn":                   fmt.Sprintf("arn:%s:kms:%s:%s:key/%s", partition(region), region, account, id),
		"CreationDate":          standInTime,
		"CustomerMasterKeySpec": "SYMMETRIC_DEFAULT",
		"Description":           "",
		"Enabled":               true,
		"EncryptionAlgorithms":  []string{"SYMMETRIC_DEFAULT"},
		"KeyId":                 id,
		"KeyManager":            manager,
		"KeySpec":               "SYMMETRIC_DEFAULT",
		"KeyState":              "Enabled",
		"KeyUsage":              "ENCRYPT_DECRYPT",
		"MultiRegion":           false,
		"Origin":                "AWS_KMS",
	}
}
