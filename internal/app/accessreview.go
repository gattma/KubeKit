package app

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	authorization "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	authorizationclient "k8s.io/client-go/kubernetes/typed/authorization/v1"
)

// accessPermission is the native Kubernetes permission a KubeKit action
// reproduces. OpenShift users must hold it themselves in the target namespace;
// the backend ServiceAccount still executes the action.
type accessPermission struct{ Verb, Group, Resource, Subresource, Name string }

var (
	permListServices        = accessPermission{Verb: "list", Resource: "services"}
	permListPods            = accessPermission{Verb: "list", Resource: "pods"}
	permReadPodLogs         = accessPermission{Verb: "get", Resource: "pods", Subresource: "log"}
	permExecPods            = accessPermission{Verb: "create", Resource: "pods", Subresource: "exec"}
	permCreateJobs          = accessPermission{Verb: "create", Group: "batch", Resource: "jobs"}
	permListJobs            = accessPermission{Verb: "list", Group: "batch", Resource: "jobs"}
	permDeleteJobs          = accessPermission{Verb: "delete", Group: "batch", Resource: "jobs"}
	permListNetworkPolicies = accessPermission{Verb: "list", Group: "networking.k8s.io", Resource: "networkpolicies"}
	permListSealedSecrets   = accessPermission{Verb: "list", Group: "bitnami.com", Resource: "sealedsecrets"}
)

// String renders the permission as e.g. "create jobs.batch" or "get pods/log".
func (p accessPermission) String() string {
	resource := p.Resource
	if p.Subresource != "" {
		resource += "/" + p.Subresource
	}
	if p.Group != "" {
		resource += "." + p.Group
	}
	return p.Verb + " " + resource
}

var errAccessUnavailable = errors.New("authorization verification unavailable")

// accessReviewFunc reports whether the session's user may perform permission in
// namespace. Errors mean the decision could not be made and must fail closed.
type accessReviewFunc func(ctx context.Context, s loginSession, namespace string, permission accessPermission) (bool, error)

// OpenShift adds these virtual groups to every OAuth-token user; RBAC bindings
// commonly target them, so reviews must include them.
var openShiftImplicitGroups = []string{"system:authenticated", "system:authenticated:oauth"}

func reviewGroups(groups []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, g := range append(append([]string{}, groups...), openShiftImplicitGroups...) {
		if g != "" && !seen[g] {
			seen[g] = true
			result = append(result, g)
		}
	}
	sort.Strings(result)
	return result
}

// subjectAccessReview asks the API server as the backend ServiceAccount. A
// SelfSubjectAccessReview with the user's token would be evaluated within the
// token's narrow OAuth scopes and deny every real action.
func subjectAccessReview(client authorizationclient.SubjectAccessReviewInterface) accessReviewFunc {
	return func(ctx context.Context, s loginSession, namespace string, p accessPermission) (bool, error) {
		review := &authorization.SubjectAccessReview{Spec: authorization.SubjectAccessReviewSpec{
			User: s.Username, UID: s.UserID, Groups: reviewGroups(s.groups),
			ResourceAttributes: &authorization.ResourceAttributes{Namespace: namespace, Verb: p.Verb, Group: p.Group, Resource: p.Resource, Subresource: p.Subresource, Name: p.Name},
		}}
		result, err := client.Create(ctx, review, metav1.CreateOptions{})
		if err != nil || result == nil {
			return false, errAccessUnavailable
		}
		return result.Status.Allowed && !result.Status.Denied, nil
	}
}

const accessCacheLimit = 4096

type accessCacheKey struct {
	user, uid, groups, namespace string
	permission                   accessPermission
}
type accessCacheEntry struct {
	allowed bool
	expires time.Time
}

// accessCache keeps allowed and denied decisions for authorizationLifetime.
// Failed reviews are never cached.
type accessCache struct {
	mu      sync.Mutex
	entries map[accessCacheKey]accessCacheEntry
	now     func() time.Time
}

func newAccessCache() *accessCache {
	return &accessCache{entries: map[accessCacheKey]accessCacheEntry{}, now: time.Now}
}
func (c *accessCache) get(k accessCacheKey) (bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[k]
	if !ok || !c.now().Before(e.expires) {
		delete(c.entries, k)
		return false, false
	}
	return e.allowed, true
}
func (c *accessCache) put(k accessCacheKey, allowed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.entries) >= accessCacheLimit {
		for key, e := range c.entries {
			if !now.Before(e.expires) {
				delete(c.entries, key)
			}
		}
		if len(c.entries) >= accessCacheLimit {
			c.entries = map[accessCacheKey]accessCacheEntry{}
		}
	}
	c.entries[k] = accessCacheEntry{allowed, now.Add(authorizationLifetime)}
}

// reviewAccess checks permissions for OpenShift sessions only. Callers must
// already have checked namespace visibility with requestAllowed.
func (a *App) reviewAccess(r *http.Request, namespace string, permissions ...accessPermission) (accessPermission, bool, error) {
	return a.reviewAccessWith(r, nil, namespace, permissions...)
}

func (a *App) reviewAccessWith(r *http.Request, review accessReviewFunc, namespace string, permissions ...accessPermission) (accessPermission, bool, error) {
	s, ok := r.Context().Value(accessContextKey{}).(loginSession)
	if !ok || s.Provider != "openshift" {
		return accessPermission{}, true, nil
	}
	if a.accessCache == nil || a.Client == nil || s.Username == "" {
		return accessPermission{}, false, errAccessUnavailable
	}
	if a.review != nil {
		review = a.review
	}
	if review == nil {
		review = subjectAccessReview(a.Client.AuthorizationV1().SubjectAccessReviews())
	}
	groups := strings.Join(reviewGroups(s.groups), "\n")
	for _, p := range permissions {
		key := accessCacheKey{s.Username, s.UserID, groups, namespace, p}
		allowed, cached := a.accessCache.get(key)
		if !cached {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			var err error
			allowed, err = review(ctx, s, namespace, p)
			cancel()
			if err != nil {
				return p, false, errAccessUnavailable
			}
			a.accessCache.put(key, allowed)
		}
		if !allowed {
			return p, false, nil
		}
	}
	return accessPermission{}, true, nil
}

// authorize enforces namespace visibility and per-action permissions for a
// direct operation and writes 403/503 on failure.
func (a *App) authorize(w http.ResponseWriter, r *http.Request, namespace string, permissions ...accessPermission) bool {
	if !a.requestAllowed(r, namespace) {
		fail(w, 403, "namespace is not allowed")
		return false
	}
	missing, allowed, err := a.reviewAccess(r, namespace, permissions...)
	if err != nil {
		fail(w, 503, errAccessUnavailable.Error())
		return false
	}
	if !allowed {
		fail(w, 403, "permission denied: "+missing.String()+" in namespace "+namespace)
		return false
	}
	return true
}

// permitted reports whether a single resource in namespace may be accessed,
// for handlers that answer inaccessible resources with 404.
func (a *App) permitted(r *http.Request, namespace string, permissions ...accessPermission) (bool, error) {
	if !a.requestAllowed(r, namespace) {
		return false, nil
	}
	_, allowed, err := a.reviewAccess(r, namespace, permissions...)
	return allowed, err
}

// authorizedNamespaces returns the request's visible namespaces in which every
// permission is allowed, for aggregate views that omit denied namespaces.
func (a *App) authorizedNamespaces(r *http.Request, permissions ...accessPermission) ([]string, error) {
	result := []string{}
	for _, n := range a.requestNamespaces(r) {
		_, allowed, err := a.reviewAccess(r, n, permissions...)
		if err != nil {
			return nil, err
		}
		if allowed {
			result = append(result, n)
		}
	}
	return result, nil
}
