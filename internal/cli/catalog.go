package cli

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func priceCmd(r *run) *cobra.Command {
	list := listCmd(r, "List VM sizes with their prices",
		func(cmd *cobra.Command, c *wec.Client) ([]wec.Price, error) {
			prices, err := c.ListPrices(cmd.Context())
			if err != nil {
				return nil, err
			}
			sort.SliceStable(prices, func(i, j int) bool { return pricePerMonth(prices[i]) < pricePerMonth(prices[j]) })
			return prices, nil
		},
		[]string{"SIZE", "CPU", "MEMORY", "CITY", "A MONTH", "AN HOUR"},
		func(p wec.Price) []string {
			hour := ""
			if p.PricePerHour != nil {
				hour = fmt.Sprintf("$%.4f", *p.PricePerHour)
			}
			return []string{p.Offering.Name, fmt.Sprint(p.Offering.CPUCount), memory(p.Offering.MemoryMB),
				zoneName(p.City), dash(priceCell(p.PricePerMonth)), ui.Dim.Render(dash(hour))}
		},
		func(p wec.Price) string { return p.Offering.ID })
	return group("price", "What VM sizes cost", []string{"prices", "pricing"}, list)
}

func pricePerMonth(p wec.Price) float64 {
	if p.PricePerMonth == nil {
		return 0
	}
	return *p.PricePerMonth
}

func priceCell(v *float64) string {
	if v == nil {
		return ""
	}
	return money(*v, "")
}
