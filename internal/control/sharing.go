package control

import (
	"context"
	"maps"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
)

type modelName struct {
	ID       string `json:"id"`
	Name     string `json:"public_name"`
	Protocol string `json:"protocol"`
}

type walletView struct {
	ID          string         `json:"id"`
	Keys        []string       `json:"keys"`
	Concurrency int            `json:"concurrency"`
	Balance     ledger.Balance `json:"balance"`
}

type poolView struct {
	ID          string   `json:"id"`
	Targets     []string `json:"targets"`
	Concurrency int      `json:"concurrency"`
	journal.Occupancy
}

type sharingView struct {
	Generation int64        `json:"generation"`
	Models     []modelName  `json:"models"`
	Wallets    []walletView `json:"wallets"`
	Pools      []poolView   `json:"capacity_pools"`
}

// This is a separate administrator view. An owner grant for one Key must
// never project the balance or the membership of its shared wallet.
func (h *handler) sharing(ctx context.Context, tx pgx.Tx, generation int64) (sharingView, error) {
	result := sharingView{Generation: generation}
	for _, id := range slices.Sorted(maps.Keys(h.rt.Models)) {
		m := h.rt.Models[id]
		if m.Name() != id {
			result.Models = append(result.Models, modelName{ID: id, Name: m.Name(), Protocol: m.Protocol})
		}
	}
	var err error
	if len(h.rt.Wallets) > 0 {
		result.Wallets, err = h.wallets(ctx, tx)
		if err != nil {
			return sharingView{}, err
		}
	}
	if len(h.rt.CapacityPools) > 0 {
		result.Pools, err = h.pools(ctx, tx)
	}
	return result, err
}

func (h *handler) wallets(ctx context.Context, tx pgx.Tx) ([]walletView, error) {
	ids := slices.Sorted(maps.Keys(h.rt.Wallets))
	physical := make([]string, len(ids))
	for n, id := range ids {
		physical[n] = ledger.SharedWalletID(id)
	}
	balances, err := ledger.Balances(ctx, tx, physical)
	if err != nil {
		return nil, err
	}
	members := make(map[string][]string)
	for _, k := range h.rt.Keys {
		if k.Wallet != "" {
			id := string(k.Wallet)
			members[id] = append(members[id], k.ID)
		}
	}
	rows := make([]walletView, len(ids))
	for n, id := range ids {
		b, ok := balances[physical[n]]
		if !ok {
			return nil, unavailable
		}
		slices.Sort(members[id])
		rows[n] = walletView{ID: id, Keys: members[id], Concurrency: h.rt.Wallets[id].Concurrency, Balance: b}
	}
	return rows, nil
}

func (h *handler) pools(ctx context.Context, tx pgx.Tx) ([]poolView, error) {
	ids := slices.Sorted(maps.Keys(h.rt.CapacityPools))
	counts, err := journal.PoolOccupancy(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	members := make(map[string][]string)
	for _, t := range h.rt.Targets {
		if t.CapacityPool != "" {
			id := string(t.CapacityPool)
			members[id] = append(members[id], t.ID)
		}
	}
	rows := make([]poolView, len(ids))
	for n, id := range ids {
		slices.Sort(members[id])
		rows[n] = poolView{ID: id, Targets: members[id], Concurrency: h.rt.CapacityPools[id].Concurrency, Occupancy: counts[id]}
	}
	return rows, nil
}
