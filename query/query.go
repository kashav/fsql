package query

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Query represents an input query.
type Query struct {
	Attributes []string
	Modifiers  map[string][]Modifier

	Sources       map[string][]string
	SourceAliases map[string]string

	ConditionTree *ConditionNode
	Limit         *int
}

// NewQuery returns a pointer to a Query.
func NewQuery() *Query {
	return &Query{
		Attributes: make([]string, 0),
		Modifiers:  make(map[string][]Modifier),
		Sources: map[string][]string{
			"include": make([]string, 0),
			"exclude": make([]string, 0),
		},
		SourceAliases: make(map[string]string),
		ConditionTree: nil,
	}
}

// HasAttribute checks if this query contains any of the provided attributes.
func (q *Query) HasAttribute(attributes ...string) bool {
	for _, attribute := range attributes {
		for _, queryAttribute := range q.Attributes {
			if attribute == queryAttribute {
				return true
			}
		}
	}
	return false
}

var errLimitReached = errors.New("result limit reached")

// Execute runs the query by walking the full path of each source and
// evaluating the condition tree for each file. This method calls workFunc on
// each "successful" file.
func (q *Query) Execute(workFunc interface{}) error {
	if q.Limit != nil && *q.Limit == 0 {
		return nil
	}
	seen := map[string]bool{}
	excluder := &regexpExclude{exclusions: q.Sources["exclude"]}
	walk := q.walkFunc(seen, excluder, workFunc)

	for _, src := range q.Sources["include"] {
		// TODO: Improve our method of detecting if src is a glob pattern. This
		// currently doesn't support usage of square brackets, since the tokenizer
		// doesn't recognize these as part of a directory.
		//
		// Pattern reference: https://golang.org/pkg/path/filepath/#Match.
		paths := []string{src}
		if strings.ContainsAny(src, "*?") {
			// If src does _resemble_ a glob pattern, we find all matches and
			// evaluate the condition tree against each.
			var err error
			paths, err = filepath.Glob(src)
			if err != nil {
				return err
			}
		}
		for _, path := range paths {
			if err := filepath.Walk(path, walk); err == errLimitReached {
				return nil
			} else if err != nil {
				return err
			}
		}
	}

	return nil
}

// walkFunc returns a filepath.WalkFunc which evaluates the condition tree
// against the given file.
func (q *Query) walkFunc(seen map[string]bool, excluder Excluder,
	workFunc interface{}) filepath.WalkFunc {
	count := 0
	return func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if path == "." {
			return nil
		}

		// Avoid walking a single directory more than once.
		if _, ok := seen[path]; ok {
			return nil
		}
		seen[path] = true

		if excluder.shouldExclude(path) {
			return nil
		}

		if ok, err := q.ConditionTree.evaluateTree(path, info); err != nil {
			return err
		} else if !ok {
			return nil
		}

		results, err := q.applyModifiers(path, info)
		if err != nil {
			return err
		}
		workFunc.(func(string, os.FileInfo, map[string]interface{}))(path, info, results)
		count++
		if q.Limit != nil && count == *q.Limit {
			return errLimitReached
		}
		return nil
	}
}
