package parser

import "strings"

// legacyElasticsearchVersion normalizes the legacy Elasticsearch resources'
// version (Terraform aws_elasticsearch_domain.elasticsearch_version,
// CloudFormation AWS::Elasticsearch::Domain ElasticsearchVersion, a bare
// "X.Y") to the "Elasticsearch_X.Y" form the OpenSearch resources use. When
// the attribute is absent, AWS's documented default applies: "Defaults to
// `1.5`" (Terraform provider docs) / "If not specified, 1.5 is used as the
// default" (CloudFormation reference), both read 2026-12-02. A present but
// unresolved value (a variable a static scan can't see) stays "" — no
// version is assumed.
func legacyElasticsearchVersion(v string, present bool) string {
	v = strings.TrimSpace(v)
	if v == "" {
		if present {
			return ""
		}
		v = "1.5"
	}
	lower := strings.ToLower(v)
	if strings.HasPrefix(lower, "elasticsearch_") || strings.HasPrefix(lower, "opensearch_") {
		return v
	}
	return "Elasticsearch_" + v
}
