package model

type DistributorRef struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

type AdminDistribution struct {
	Ancestors []DistributorRef `json:"ancestors,omitempty"`
	Customers int64            `json:"customers"`
	Children  int64            `json:"children"`
}

// FillAdminDistribution resolves one page in batches. Customer ownership comes
// from the binding, while only distributors use parent_reseller_id.
func FillAdminDistribution(orgs []*Organization) error {
	if len(orgs) == 0 {
		return nil
	}
	ids := make([]int, 0, len(orgs))
	distributors := map[int]*AdminDistribution{}
	for _, o := range orgs {
		ids = append(ids, o.Id)
		if o.Type == OrgTypeReseller {
			o.Distribution = &AdminDistribution{}
			distributors[o.Id] = o.Distribution
		}
	}
	var links []ResellerCustomerLink
	if err := DB.Where("customer_org_id IN ?", ids).Find(&links).Error; err != nil {
		return err
	}
	owners := map[int]int{}
	for _, l := range links {
		owners[l.CustomerOrgId] = l.ResellerOrgId
	}
	var upstream []int
	for _, o := range orgs {
		if owner := owners[o.Id]; owner > 0 {
			o.IsCustomer = true
			o.Distribution = &AdminDistribution{}
			upstream = append(upstream, owner)
		} else if o.Type == OrgTypeReseller && o.ParentResellerId > 0 {
			upstream = append(upstream, o.ParentResellerId)
		}
	}
	refs := map[int]Organization{}
	for range 2 {
		if len(upstream) == 0 {
			break
		}
		var rows []Organization
		if err := DB.Select("id", "name", "parent_reseller_id").Where("type = ? AND id IN ?", OrgTypeReseller, upstream).Find(&rows).Error; err != nil {
			return err
		}
		upstream = nil
		for _, r := range rows {
			refs[r.Id] = r
			if r.ParentResellerId > 0 {
				upstream = append(upstream, r.ParentResellerId)
			}
		}
	}
	for _, o := range orgs {
		if o.Distribution == nil {
			continue
		}
		parent := o.ParentResellerId
		owner := owners[o.Id]
		if owner > 0 {
			parent = refs[owner].ParentResellerId
		}
		for _, id := range []int{parent, owner} {
			if id > 0 {
				o.Distribution.Ancestors = append(o.Distribution.Ancestors, DistributorRef{Id: id, Name: refs[id].Name})
			}
		}
	}
	if len(distributors) == 0 {
		return nil
	}
	var customers []struct {
		ResellerOrgId int
		Total         int64
	}
	if err := DB.Model(&ResellerCustomerLink{}).Select("reseller_org_id, COUNT(*) AS total").Where("reseller_org_id IN ?", ids).Group("reseller_org_id").Scan(&customers).Error; err != nil {
		return err
	}
	for _, row := range customers {
		if d := distributors[row.ResellerOrgId]; d != nil {
			d.Customers = row.Total
		}
	}
	var children []struct {
		ParentResellerId int
		Total            int64
	}
	if err := DB.Model(&Organization{}).Select("parent_reseller_id, COUNT(*) AS total").Where("type = ? AND parent_reseller_id IN ?", OrgTypeReseller, ids).Group("parent_reseller_id").Scan(&children).Error; err != nil {
		return err
	}
	for _, row := range children {
		if d := distributors[row.ParentResellerId]; d != nil {
			d.Children = row.Total
		}
	}
	return nil
}
