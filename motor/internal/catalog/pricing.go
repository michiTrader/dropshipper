package catalog

import "math"

func (p *Product) resolveOfferTotals() {
	p.Offers = append([]Offer(nil), p.Offers...)
	for i, o := range p.Offers {
		p.Offers[i], _ = o.AtQuantity(o.Units)
	}
}

// AtQuantity resolves the total for an exact bundle or a minimum-quantity rule.
func (o Offer) AtQuantity(units int) (Offer, bool) {
	if units < 1 || o.Units < 1 || o.UnitPrice < 0 || (o.Minimum && (units < o.Units || o.UnitPrice == 0)) || (!o.Minimum && units != o.Units) {
		return Offer{}, false
	}
	if o.UnitPrice > 0 {
		if int64(units) > math.MaxInt64/o.UnitPrice {
			return Offer{}, false
		}
		o.Price = int64(units) * o.UnitPrice
	}
	o.Units = units
	return o, o.Price > 0
}

// PriceForQuantity prefers an exact bundle, then the highest applicable minimum.
// The individual offer sets the standard price when there is no matching rule.
func (p Product) PriceForQuantity(units int) (Offer, bool) {
	if units < 1 {
		return Offer{}, false
	}
	var exact, tier, single Offer
	for _, o := range p.Offers {
		if o.Minimum {
			if o.Units <= units && o.Units > tier.Units {
				tier = o
			}
			continue
		}
		o, ok := o.AtQuantity(o.Units)
		if !ok {
			continue
		}
		if o.Units == units && (exact.Price == 0 || o.Price < exact.Price) {
			exact = o
		}
		if o.Units == 1 && (single.Price == 0 || o.Price < single.Price) {
			single = o
		}
	}
	if exact.Price > 0 {
		return exact, true
	}
	if tier.Units > 0 {
		return tier.AtQuantity(units)
	}
	if single.Price > 0 {
		single.UnitPrice, single.Units = single.Price, units
		return single.AtQuantity(units)
	}
	return Offer{}, false
}
