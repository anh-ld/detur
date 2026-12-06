package pipeline

import (
	"hash/fnv"
	"net/http"
	"net/url"
	"strings"
	"time"

	"detur.dev/server/internal/httpx"
	"detur.dev/server/internal/store"
	"detur.dev/server/internal/ua"
)

type resolvedRoute struct {
	Variant     string
	Destination string
	IOS         string
	Android     string
	FallbackURL string
}

func evaluateRules(rules []store.LinkRule, baseLink store.Link, req *http.Request, q url.Values, now time.Time) resolvedRoute {
	resolved := resolvedRoute{
		Variant:     "",
		Destination: baseLink.URL,
		IOS:         baseLink.IOS,
		Android:     baseLink.Android,
		FallbackURL: baseLink.FallbackURL,
	}

	for _, rule := range rules {
		if matchRuleCond(rule.Cond, req, q, now) {
			applyRuleAction(&resolved, rule, baseLink, req)
			return resolved
		}
	}

	return resolved
}

func matchRuleCond(cond store.RuleCond, req *http.Request, q url.Values, now time.Time) bool {
	if cond.Platform != "" {
		if ua.ClickPlatform(req.UserAgent()) != strings.ToLower(strings.TrimSpace(cond.Platform)) {
			return false
		}
	}

	if cond.Lang != "" {
		if !matchLang(req.Header.Get("Accept-Language"), cond.Lang) {
			return false
		}
	}

	if cond.ParamKey != "" {
		if q == nil || !q.Has(cond.ParamKey) {
			return false
		}
		if cond.ParamVal != "" && q.Get(cond.ParamKey) != cond.ParamVal {
			return false
		}
	}

	if cond.From != nil && now.Before(*cond.From) {
		return false
	}
	if cond.Until != nil && now.After(*cond.Until) {
		return false
	}

	return true
}

func primaryLang(al string) string {
	primary, _, _ := strings.Cut(al, ",")
	primary, _, _ = strings.Cut(primary, ";")
	return strings.TrimSpace(primary)
}

func matchLang(acceptLang, ruleLang string) bool {
	if ruleLang == "" {
		return true
	}
	ruleLang = strings.ToLower(strings.TrimSpace(ruleLang))
	primary := strings.ToLower(primaryLang(acceptLang))
	if primary == "" {
		return false
	}
	return primary == ruleLang || strings.HasPrefix(primary, ruleLang+"-") || strings.HasPrefix(primary, ruleLang+"_")
}

func applyTargets(resolved *resolvedRoute, targets store.RuleTargets) {
	if targets.Destination != "" {
		resolved.Destination = targets.Destination
	}
	if targets.IOS != "" {
		resolved.IOS = targets.IOS
	}
	if targets.Android != "" {
		resolved.Android = targets.Android
	}
	if targets.FallbackURL != "" {
		resolved.FallbackURL = targets.FallbackURL
	}
}

func applyRuleAction(resolved *resolvedRoute, rule store.LinkRule, baseLink store.Link, req *http.Request) {
	action := rule.Action
	if len(action.Split) > 0 {
		bucket := hashBucket(baseLink.ID, httpx.RemoteIP(req), req.UserAgent())

		var selected store.SplitVariant
		acc := 0
		for _, v := range action.Split {
			acc += v.Weight
			if bucket < acc {
				selected = v
				break
			}
		}
		if selected.Name == "" {
			selected = action.Split[len(action.Split)-1]
		}

		resolved.Variant = selected.Name
		applyTargets(resolved, selected.Targets)
		return
	}

	if action.Targets != nil {
		resolved.Variant = rule.Name
		applyTargets(resolved, *action.Targets)
	}
}

func hashBucket(linkID, ip, userAgent string) int {
	h := fnv.New64a()
	for _, s := range []string{linkID, "|", ip, "|", userAgent} {
		_, _ = h.Write([]byte(s))
	}
	return int(h.Sum64() % 100)
}
