package awsmock

import (
	"fmt"
	"net/http"
	"strings"
)

// handleSecretsManager answers DescribeSecret and GetResourcePolicy, the
// two calls of data "aws_secretsmanager_secret" (the secret's metadata:
// ARN, name). The secret's value (GetSecretValue, data
// "aws_secretsmanager_secret_version") is never answered: it could be
// anything, and a stand-in breaks a jsondecode().
func (s *Server) handleSecretsManager(w http.ResponseWriter, r *http.Request) {
	region := requestRegion(r)
	if region == "" || s.lookupBlocked(KindSecret) {
		jsonUnrecognizedClient(w)
		return
	}
	target := r.Header.Get("X-Amz-Target")
	if target != "secretsmanager.DescribeSecret" && target != "secretsmanager.GetResourcePolicy" {
		jsonUnrecognizedClient(w)
		return
	}
	var req struct {
		SecretId string `json:"SecretId"`
	}
	if !readJSON(r, &req) || req.SecretId == "" {
		jsonUnrecognizedClient(w)
		return
	}
	arn, name := secretARN(region, req.SecretId)
	if target == "secretsmanager.GetResourcePolicy" {
		writeJSON(w, map[string]interface{}{"ARN": arn, "Name": name})
		return
	}
	s.record(Answer{Kind: KindSecret, Region: region, Detail: name})
	writeJSON(w, map[string]interface{}{
		"ARN":                arn,
		"Name":               name,
		"Description":        "",
		"CreatedDate":        standInTime,
		"LastChangedDate":    standInTime,
		"RotationEnabled":    false,
		"Tags":               []interface{}{},
		"VersionIdsToStages": map[string][]string{},
	})
}

// secretARN is the ARN and name of a SecretId given as a name or ARN. A
// name gets the stand-in account and a stable six-character suffix, as
// Secrets Manager adds one to every secret ARN.
func secretARN(region, id string) (arn, name string) {
	if strings.HasPrefix(id, "arn:") {
		name = id
		if i := strings.Index(id, ":secret:"); i != -1 {
			name = id[i+len(":secret:"):]
			// The ARN ends in -XXXXXX after the name.
			if j := strings.LastIndex(name, "-"); j != -1 && len(name)-j == 7 {
				name = name[:j]
			}
		}
		return id, name
	}
	suffix := standInUpper(region+"|secret|"+id, 6)
	return fmt.Sprintf("arn:%s:secretsmanager:%s:%s:secret:%s-%s", partition(region), region, AccountID, id, suffix), id
}
