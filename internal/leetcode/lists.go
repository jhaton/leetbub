package leetcode

import (
	"context"
	"fmt"
	"sync"
)

// ProblemList is a user favorite list or a LeetCode study plan.
type ProblemList struct {
	Slug    string
	Name    string
	Count   int
	Kind    string // "mine" (created), "saved" (followed), or "plan" (study plan)
	Premium bool
}

// ListSection is a named group of problems; flat lists have one unnamed section.
type ListSection struct {
	Name  string
	Slugs []string
}

type ListDetail struct {
	Name     string
	Sections []ListSection
}

type favorite struct {
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	QuestionNumber int    `json:"questionNumber"`
}

// MyLists returns the signed-in user's created and followed lists.
func (c *Client) MyLists(ctx context.Context) ([]ProblemList, error) {
	if !c.HasAuth() {
		return nil, ErrAuth
	}
	var out struct {
		Created struct {
			Favorites []favorite `json:"favorites"`
		} `json:"myCreatedFavoriteList"`
		Collected struct {
			Favorites []favorite `json:"favorites"`
		} `json:"myCollectedFavoriteList"`
	}
	const q = `query {
  myCreatedFavoriteList { favorites { slug name questionNumber } }
  myCollectedFavoriteList { favorites { slug name questionNumber } }
}`
	if err := c.graphql(ctx, q, nil, "/problem-list/", &out); err != nil {
		return nil, err
	}
	var lists []ProblemList
	for _, f := range out.Created.Favorites {
		lists = append(lists, ProblemList{Slug: f.Slug, Name: f.Name, Count: f.QuestionNumber, Kind: "mine"})
	}
	for _, f := range out.Collected.Favorites {
		lists = append(lists, ProblemList{Slug: f.Slug, Name: f.Name, Count: f.QuestionNumber, Kind: "saved"})
	}
	return lists, nil
}

// StudyPlans returns every study plan across LeetCode's catalogs.
func (c *Client) StudyPlans(ctx context.Context) ([]ProblemList, error) {
	var cats struct {
		Catalogs []struct {
			Slug string `json:"slug"`
		} `json:"studyPlanV2Catalogs"`
	}
	if err := c.graphql(ctx, `query { studyPlanV2Catalogs { slug } }`, nil, "/studyplan/", &cats); err != nil {
		return nil, err
	}
	const q = `query plans($catalogSlug: String!) {
  studyPlansV2ByCatalog(catalogSlug: $catalogSlug, offset: 0, limit: 100) {
    studyPlans { slug name questionNum premiumOnly }
  }
}`
	results := make([][]ProblemList, len(cats.Catalogs))
	errs := make([]error, len(cats.Catalogs))
	var wg sync.WaitGroup
	for i, cat := range cats.Catalogs {
		wg.Go(func() {
			var out struct {
				ByCatalog struct {
					StudyPlans []struct {
						Slug        string `json:"slug"`
						Name        string `json:"name"`
						QuestionNum int    `json:"questionNum"`
						PremiumOnly bool   `json:"premiumOnly"`
					} `json:"studyPlans"`
				} `json:"studyPlansV2ByCatalog"`
			}
			if errs[i] = c.graphql(ctx, q, map[string]any{"catalogSlug": cat.Slug}, "/studyplan/", &out); errs[i] != nil {
				return
			}
			for _, p := range out.ByCatalog.StudyPlans {
				results[i] = append(results[i], ProblemList{Slug: p.Slug, Name: p.Name, Count: p.QuestionNum, Kind: "plan", Premium: p.PremiumOnly})
			}
		})
	}
	wg.Wait()
	var plans []ProblemList
	for i, r := range results {
		if errs[i] != nil {
			return nil, errs[i]
		}
		plans = append(plans, r...)
	}
	return plans, nil
}

// ListDetail fetches a list's problems in order.
func (c *Client) ListDetail(ctx context.Context, l ProblemList) (*ListDetail, error) {
	if l.Kind == "plan" {
		return c.studyPlan(ctx, l.Slug)
	}
	return c.favoriteList(ctx, l)
}

func (c *Client) studyPlan(ctx context.Context, slug string) (*ListDetail, error) {
	var out struct {
		Detail *struct {
			Name   string `json:"name"`
			Groups []struct {
				Name      string `json:"name"`
				Questions []struct {
					TitleSlug string `json:"titleSlug"`
				} `json:"questions"`
			} `json:"planSubGroups"`
		} `json:"studyPlanV2Detail"`
	}
	const q = `query plan($planSlug: String!) {
  studyPlanV2Detail(planSlug: $planSlug) { name planSubGroups { name questions { titleSlug } } }
}`
	if err := c.graphql(ctx, q, map[string]any{"planSlug": slug}, "/studyplan/"+slug+"/", &out); err != nil {
		return nil, err
	}
	if out.Detail == nil {
		return nil, fmt.Errorf("study plan %q not found", slug)
	}
	d := &ListDetail{Name: out.Detail.Name}
	for _, g := range out.Detail.Groups {
		sec := ListSection{Name: g.Name}
		for _, q := range g.Questions {
			sec.Slugs = append(sec.Slugs, q.TitleSlug)
		}
		d.Sections = append(d.Sections, sec)
	}
	return d, nil
}

func (c *Client) favoriteList(ctx context.Context, l ProblemList) (*ListDetail, error) {
	const q = `query list($favoriteSlug: String!, $skip: Int!, $limit: Int!) {
  favoriteQuestionList(favoriteSlug: $favoriteSlug, skip: $skip, limit: $limit) {
    totalLength hasMore questions { titleSlug }
  }
}`
	var sec ListSection
	for {
		var out struct {
			List *struct {
				HasMore   bool `json:"hasMore"`
				Questions []struct {
					TitleSlug string `json:"titleSlug"`
				} `json:"questions"`
			} `json:"favoriteQuestionList"`
		}
		vars := map[string]any{"favoriteSlug": l.Slug, "skip": len(sec.Slugs), "limit": listPageSize}
		if err := c.graphql(ctx, q, vars, "/problem-list/"+l.Slug+"/", &out); err != nil {
			return nil, err
		}
		if out.List == nil {
			return nil, fmt.Errorf("list %q not found", l.Name)
		}
		for _, qq := range out.List.Questions {
			sec.Slugs = append(sec.Slugs, qq.TitleSlug)
		}
		if !out.List.HasMore || len(out.List.Questions) == 0 {
			break
		}
	}
	return &ListDetail{Name: l.Name, Sections: []ListSection{sec}}, nil
}
