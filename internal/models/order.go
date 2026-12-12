package models

type Order struct {
	Resident string
	R_floor int
	R_nr int
	Beverage string
	Amount int
	Price int
	Date string
	Paid bool
}

// Total is amount × unit price in cents.
func (o Order) Total() int {
	return o.Amount * o.Price
}

type OrderItem struct {
	Name string
	Amount int
}
