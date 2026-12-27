package proxy

import (
	"context"
	"net/http"
	"sync"

	"wireveil/internal/transaction"
)

type pendingRequest struct {
	id       string
	tx       *transaction.Transaction
	decision chan bool
}

type interceptState struct {
	mu        sync.RWMutex
	enabled   bool
	pending   map[string]*pendingRequest
	pendingMu sync.Mutex
}

func (p *Proxy) initIntercept() {
	if p.intercept == nil {
		p.intercept = &interceptState{pending: make(map[string]*pendingRequest)}
	}
}

func (p *Proxy) InterceptEnabled() bool {
	p.initIntercept()
	p.intercept.mu.RLock()
	defer p.intercept.mu.RUnlock()
	return p.intercept.enabled
}

func (p *Proxy) SetIntercept(enabled bool) {
	p.initIntercept()
	p.intercept.mu.Lock()
	wasEnabled := p.intercept.enabled
	p.intercept.enabled = enabled
	p.intercept.mu.Unlock()

	if wasEnabled && !enabled {
		// Auto-forward any remaining paused requests.
		p.intercept.pendingMu.Lock()
		for _, pr := range p.intercept.pending {
			select {
			case pr.decision <- true:
			default:
			}
		}
		p.intercept.pendingMu.Unlock()
	}
}

// registerPending stores a paused request.
func (p *Proxy) registerPending(pr *pendingRequest) {
	p.initIntercept()
	p.intercept.pendingMu.Lock()
	defer p.intercept.pendingMu.Unlock()
	p.intercept.pending[pr.id] = pr
}

func (p *Proxy) unregisterPending(id string) {
	p.initIntercept()
	p.intercept.pendingMu.Lock()
	defer p.intercept.pendingMu.Unlock()
	delete(p.intercept.pending, id)
}

// DecideIntercept forwards (true) or drops (false) a paused request.
func (p *Proxy) DecideIntercept(id string, forward bool) bool {
	p.initIntercept()
	p.intercept.pendingMu.Lock()
	pr, ok := p.intercept.pending[id]
	p.intercept.pendingMu.Unlock()
	if !ok {
		return false
	}
	select {
	case pr.decision <- forward:
	default:
	}
	return true
}

// InterceptRequest pauses the request if intercept mode is on.
// It returns true if the request should be forwarded.
func (p *Proxy) InterceptRequest(ctx context.Context, tx *transaction.Transaction, req *http.Request, body []byte) bool {
	p.initIntercept()
	if !p.InterceptEnabled() {
		return true
	}

	pr := &pendingRequest{
		id:       tx.ID,
		tx:       tx,
		decision: make(chan bool, 1),
	}
	p.registerPending(pr)

	tx.Pending = true
	p.publishUpdate(tx)

	select {
	case forward := <-pr.decision:
		p.unregisterPending(tx.ID)
		if !forward {
			tx.Pending = false
			tx.Dropped = true
			tx.StatusCode = http.StatusBadGateway
			p.publishUpdate(tx)
			return false
		}
		tx.Pending = false
		p.publishUpdate(tx)
		return true
	case <-ctx.Done():
		p.unregisterPending(tx.ID)
		tx.Pending = false
		tx.Dropped = true
		tx.StatusCode = http.StatusBadGateway
		p.publishUpdate(tx)
		return false
	}
}

// publishUpdate stores and broadcasts a transaction update.
func (p *Proxy) publishUpdate(tx *transaction.Transaction) {
	if p.Store != nil {
		p.Store.Update(tx)
	}
	if p.Transactions != nil {
		select {
		case p.Transactions <- tx:
		default:
		}
	}
}
