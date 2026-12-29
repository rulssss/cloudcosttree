package cfntemplate

import (
	"strings"
	"unicode"
)

// domain adds what SAM makes for the custom domain of an API: the domain,
// one mapping for each base path and the DNS records.
func (s *samExpander) domain(id string, props map[string]any, http bool, tags []any) {
	d, ok := props["Domain"].(map[string]any)
	if !ok {
		return
	}
	endpoint := d["EndpointConfiguration"]
	if endpoint == nil {
		endpoint = "REGIONAL"
	}
	private := !http && endpoint == "PRIVATE"
	var domain map[string]any
	domainType, domainID := "AWS::ApiGateway::DomainName", "ApiGatewayDomainName"+samHash(d["DomainName"])
	mappingType, mappingID, pathProperty := "AWS::ApiGateway::BasePathMapping", "BasePathMapping", "BasePath"
	if http || private {
		domainID = "ApiGatewayDomainNameV2" + samHash(d["DomainName"])
	}
	if http {
		domainType = "AWS::ApiGatewayV2::DomainName"
		mappingType, mappingID, pathProperty = "AWS::ApiGatewayV2::ApiMapping", "ApiMapping", "ApiMappingKey"
		domain = pick(d, "DomainName", "MutualTlsAuthentication")
		config := pick(d, "CertificateArn", "OwnershipVerificationCertificateArn", "SecurityPolicy")
		config["EndpointType"] = endpoint
		domain["DomainNameConfigurations"] = []any{config}
	} else {
		if private {
			domainType, mappingType = domainType+"V2", mappingType+"V2"
		}
		domain = pick(d, "DomainName", "EndpointAccessMode", "MutualTlsAuthentication", "OwnershipVerificationCertificateArn", "Policy", "SecurityPolicy")
		certificate := "CertificateArn"
		if endpoint == "REGIONAL" {
			certificate = "RegionalCertificateArn"
		}
		rename(domain, d, "CertificateArn", certificate)
		domain["EndpointConfiguration"] = map[string]any{"Types": []any{endpoint}}
	}
	s.generate(domainID, domainType, domain, tags)

	paths, ok := d["BasePath"].([]any)
	if !ok {
		paths = []any{d["BasePath"]}
	}
	for _, path := range paths {
		mapping := map[string]any{"DomainName": ref(domainID), "Stage": ref(id + ".Stage")}
		if private {
			mapping = map[string]any{"DomainNameArn": ref(domainID), "Stage": ref(id + ".Stage")}
		}
		if http {
			mapping["ApiId"] = ref(id)
		} else {
			mapping["RestApiId"] = ref(id)
		}
		text, _ := path.(string)
		plain := strings.Map(func(c rune) rune {
			if unicode.IsLetter(c) || unicode.IsNumber(c) {
				return c
			}
			return -1
		}, text)
		if text != "" {
			mapping[pathProperty] = strings.Trim(text, "/")
			if !http && (d["NormalizeBasePath"] == nil || s.isTrue(d["NormalizeBasePath"])) {
				mapping[pathProperty] = plain
			}
		}
		s.generate(id+plain+mappingID, mappingType, mapping, nil)
	}
	if access, ok := d["AccessAssociation"].(map[string]any); ok && private {
		s.generate("DomainNameAccessAssociation"+samHash([]any{access["VpcEndpointId"], domainID}), "AWS::ApiGateway::DomainNameAccessAssociation", map[string]any{
			"DomainNameArn": ref(domainID), "AccessAssociationSourceType": "VPCE", "AccessAssociationSource": access["VpcEndpointId"],
		}, tags)
	}
	s.records(d, http)
}

// records adds the DNS records of a domain. The domains of a hosted zone
// share one group, except those that ask for their own.
func (s *samExpander) records(domain map[string]any, http bool) {
	route, ok := domain["Route53"].(map[string]any)
	if !ok {
		return
	}
	zone := route["HostedZoneId"]
	if zone == nil {
		zone = route["HostedZoneName"]
	}
	id := "RecordSetGroup" + samHash(zone)
	if !http && s.isTrue(route["SeparateRecordSetGroup"]) {
		id = "RecordSetGroup" + samHash([]any{zone, domain["DomainName"]})
	}
	group := pick(route, "HostedZoneId", "HostedZoneName")
	if was, ok := s.generated[id].(map[string]any); ok {
		group = was["Properties"].(map[string]any)
	}
	records, _ := group["RecordSets"].([]any)
	records = append(records, map[string]any{"Name": domain["DomainName"], "Type": "A"})
	if s.isTrue(route["IpV6"]) {
		records = append(records, map[string]any{"Name": domain["DomainName"], "Type": "AAAA"})
	}
	group["RecordSets"] = records
	s.generate(id, "AWS::Route53::RecordSetGroup", group, nil)
}

// authorizers adds the permission of each Lambda authorizer. A REST API
// gives it unless told not to; an HTTP API, only when told to.
func (s *samExpander) authorizers(id string, props map[string]any, http bool) {
	auth, _ := props["Auth"].(map[string]any)
	authorizers, _ := auth["Authorizers"].(map[string]any)
	for name, a := range authorizers {
		a, _ := a.(map[string]any)
		allowed := !s.isTrue(a["DisableFunctionDefaultPermissions"])
		if http {
			allowed = s.isTrue(a["EnableFunctionDefaultPermissions"])
		}
		if a["FunctionArn"] != nil && allowed {
			s.permission(id+name+"AuthorizerPermission", samTarget{ref: a["FunctionArn"]}, "apigateway.amazonaws.com")
		}
	}
}

// usagePlan adds a REST API's usage plan with its key. The APIs with a
// SHARED one have it together.
func (s *samExpander) usagePlan(id, stage string, props map[string]any, tags []any) {
	auth, _ := props["Auth"].(map[string]any)
	asked, _ := auth["UsagePlan"].(map[string]any)
	prefix := id
	switch kind, _ := s.value(asked["CreateUsagePlan"]).(string); {
	case kind == "SHARED":
		prefix = "Serverless"
	case kind != "PER_API" && (kind != "" || !s.isTrue(asked["CreateUsagePlan"])):
		return
	}
	plan := pick(asked, "Description", "Quota", "Throttle", "UsagePlanName")
	if was, ok := s.generated[prefix+"UsagePlan"].(map[string]any); ok {
		for k, v := range was["Properties"].(map[string]any) {
			if plan[k] == nil {
				plan[k] = v
			}
		}
	}
	stages, _ := plan["ApiStages"].([]any)
	plan["ApiStages"] = append(stages, map[string]any{"ApiId": ref(id), "Stage": ref(stage)})
	planTags := tags
	if own, ok := asked["Tags"].([]any); ok && len(tags) == 0 {
		planTags = own
	}
	s.generate(prefix+"UsagePlan", "AWS::ApiGateway::UsagePlan", plan, planTags)
	s.generate(prefix+"ApiKey", "AWS::ApiGateway::ApiKey", map[string]any{"Enabled": true, "StageKeys": plan["ApiStages"]}, tags)
	s.generate(prefix+"UsagePlanKey", "AWS::ApiGateway::UsagePlanKey", map[string]any{
		"KeyId": ref(prefix + "ApiKey"), "KeyType": "API_KEY", "UsagePlanId": ref(prefix + "UsagePlan"),
	}, nil)
}
