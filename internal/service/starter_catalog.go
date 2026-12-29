package service

import "github.com/Elissa-DI/tavola/internal/domain"

// starterCategory pairs a suggested category with the station that prepares it.
type starterCategory struct {
	key, name, description string
	station                domain.StationKind
	dishes                 []domain.StarterDish
}

func dish(key, name, description string, cents int64, prep int, diets, allergens []string) domain.StarterDish {
	if diets == nil {
		diets = []string{}
	}
	if allergens == nil {
		allergens = []string{}
	}
	return domain.StarterDish{
		Key: key, Name: name, Description: description, PriceCents: cents, PrepMinutes: prep,
		DietaryTags: diets, Allergens: allergens,
	}
}

type tags = []string

var (
	catStarters = starterCategory{"starters", "Starters", "Small plates to open the meal", domain.StationKitchen, []domain.StarterDish{
		dish("soup", "Soup of the day", "Served with toasted bread", 400, 10, tags{"vegetarian"}, tags{"gluten"}),
		dish("garden-salad", "Garden salad", "Leaves, tomato, cucumber and a light dressing", 450, 8, tags{"vegan", "gluten-free"}, nil),
	}}
	catMains = starterCategory{"mains", "Main courses", "The heart of the menu", domain.StationKitchen, []domain.StarterDish{
		dish("grilled-chicken", "Grilled chicken", "Half chicken with a side of your choice", 1200, 25, tags{"gluten-free"}, nil),
		dish("grilled-tilapia", "Grilled tilapia", "Whole fish with lemon and herbs", 1400, 30, tags{"gluten-free"}, tags{"fish"}),
	}}
	catSides = starterCategory{"sides", "Sides", "To go with a main course", domain.StationKitchen, []domain.StarterDish{
		dish("fries", "French fries", "Crisp and salted", 300, 10, tags{"vegan"}, nil),
		dish("steamed-rice", "Steamed rice", "Plain long-grain rice", 250, 10, tags{"vegan", "gluten-free"}, nil),
	}}
	catDesserts = starterCategory{"desserts", "Desserts", "Something sweet to finish", domain.StationKitchen, []domain.StarterDish{
		dish("chocolate-cake", "Chocolate cake", "A warm slice with cream", 500, 5, tags{"vegetarian"}, tags{"gluten", "dairy", "eggs"}),
		dish("fruit-plate", "Fruit plate", "Fresh fruit of the season", 400, 5, tags{"vegan", "gluten-free"}, nil),
	}}
	catSnacks = starterCategory{"snacks", "Bar snacks", "Plates to share with a drink", domain.StationKitchen, []domain.StarterDish{
		dish("chicken-wings", "Chicken wings", "Eight pieces with a spicy sauce", 700, 15, tags{"spicy"}, nil),
		dish("meat-skewers", "Meat skewers", "Three grilled skewers", 600, 15, nil, nil),
	}}
	catCocktails = starterCategory{"cocktails", "Cocktails", "Classics and house creations", domain.StationBar, []domain.StarterDish{
		dish("mojito", "Mojito", "Rum, mint, lime and soda", 800, 5, tags{"vegan"}, nil),
		dish("virgin-mojito", "Virgin mojito", "Mint, lime and soda", 500, 5, tags{"vegan", "alcohol-free"}, nil),
	}}
	catBeer = starterCategory{"beer", "Beers and ciders", "Draught and bottled", domain.StationBar, []domain.StarterDish{
		dish("draught-beer", "Draught beer", "50 cl", 300, 2, nil, tags{"gluten"}),
		dish("bottled-beer", "Bottled beer", "33 cl", 250, 2, nil, tags{"gluten"}),
	}}
	catWine = starterCategory{"wine", "Wines", "By the glass or the bottle", domain.StationBar, []domain.StarterDish{
		dish("house-red", "House red", "One glass", 500, 2, nil, tags{"sulphites"}),
		dish("house-white", "House white", "One glass", 500, 2, nil, tags{"sulphites"}),
	}}
	catSpirits = starterCategory{"spirits", "Spirits", "Served neat, on ice or mixed", domain.StationBar, []domain.StarterDish{
		dish("whisky", "Whisky", "4 cl", 600, 2, nil, tags{"gluten"}),
		dish("gin-tonic", "Gin and tonic", "With a slice of lemon", 700, 3, nil, nil),
	}}
	catSoft = starterCategory{"soft-drinks", "Soft drinks", "Cold drinks without alcohol", domain.StationBar, []domain.StarterDish{
		dish("soda", "Soda", "33 cl bottle", 150, 1, tags{"vegan", "alcohol-free"}, nil),
		dish("still-water", "Still water", "50 cl bottle", 100, 1, tags{"vegan", "alcohol-free"}, nil),
	}}
	catCoffee = starterCategory{"coffee", "Coffee", "Freshly brewed", domain.StationBar, []domain.StarterDish{
		dish("espresso", "Espresso", "A single shot", 200, 3, tags{"vegan"}, nil),
		dish("cappuccino", "Cappuccino", "Espresso with steamed milk", 300, 4, tags{"vegetarian"}, tags{"dairy"}),
	}}
	catTea = starterCategory{"tea", "Tea and infusions", "By the cup or the pot", domain.StationBar, []domain.StarterDish{
		dish("black-tea", "Black tea", "One cup", 150, 3, tags{"vegan"}, nil),
		dish("ginger-tea", "Ginger tea", "Fresh ginger and lemon", 200, 5, tags{"vegan"}, nil),
	}}
	catPastries = starterCategory{"pastries", "Pastries and cakes", "Baked in the morning", domain.StationKitchen, []domain.StarterDish{
		dish("croissant", "Butter croissant", "Served warm", 200, 3, tags{"vegetarian"}, tags{"gluten", "dairy", "eggs"}),
		dish("banana-bread", "Banana bread", "One slice", 250, 2, tags{"vegetarian"}, tags{"gluten", "eggs"}),
	}}
	catSandwiches = starterCategory{"sandwiches", "Sandwiches and salads", "For a light lunch", domain.StationKitchen, []domain.StarterDish{
		dish("club-sandwich", "Club sandwich", "Chicken, egg, tomato and fries", 700, 12, nil, tags{"gluten", "eggs"}),
		dish("avocado-toast", "Avocado toast", "On country bread", 500, 8, tags{"vegan"}, tags{"gluten"}),
	}}
	catBreakfast = starterCategory{"breakfast", "Breakfast", "Served in the morning", domain.StationKitchen, []domain.StarterDish{
		dish("full-breakfast", "Full breakfast", "Eggs, sausage, toast and a hot drink", 900, 15, nil, tags{"eggs", "gluten"}),
		dish("spanish-omelette", "Spanish omelette", "Eggs, potato and onion", 500, 12, tags{"vegetarian", "gluten-free"}, tags{"eggs"}),
	}}
	catRoomService = starterCategory{"room-service", "Room service", "Dishes that travel well to the rooms", domain.StationKitchen, []domain.StarterDish{
		dish("house-burger", "House burger", "Beef, cheese and fries", 1000, 20, nil, tags{"gluten", "dairy"}),
		dish("spaghetti-bolognese", "Spaghetti bolognese", "With a slow-cooked beef sauce", 1000, 18, nil, tags{"gluten"}),
	}}
)

// starterCategories picks the categories that fit the kind of venue. Unknown
// types get the restaurant set.
func starterCategories(venueType string) []starterCategory {
	switch venueType {
	case "bar":
		return []starterCategory{catCocktails, catBeer, catWine, catSpirits, catSoft, catSnacks}
	case "cafe":
		return []starterCategory{catCoffee, catTea, catPastries, catBreakfast, catSandwiches, catSoft}
	case "hotel":
		return []starterCategory{catBreakfast, catStarters, catMains, catDesserts, catRoomService, catCocktails, catSoft, catCoffee}
	case "hybrid":
		return []starterCategory{catStarters, catMains, catSides, catDesserts, catCocktails, catBeer, catWine, catSoft}
	default:
		return []starterCategory{catStarters, catMains, catSides, catDesserts, catSoft, catBeer, catWine}
	}
}

func starterStations(venueType string) []domain.StarterRow {
	bar := domain.StarterRow{Key: "main-bar", Name: "Main Bar", StationKind: domain.StationBar}
	if venueType == "cafe" {
		bar.Name = "Coffee Bar"
	}
	return []domain.StarterRow{
		{Key: "main-kitchen", Name: "Main Kitchen", StationKind: domain.StationKitchen},
		bar,
	}
}

func starterTables(venueType string) []domain.StarterRow {
	table := func(key, name, zone string, seats int) domain.StarterRow {
		return domain.StarterRow{Key: key, Name: name, TableKind: domain.TableKindTable, Zone: zone, Seats: seats}
	}
	room := func(key, name, zone string, seats int) domain.StarterRow {
		return domain.StarterRow{Key: key, Name: name, TableKind: domain.TableKindRoom, Zone: zone, Seats: seats}
	}
	switch venueType {
	case "bar":
		return []domain.StarterRow{
			table("t1", "High table 1", "Bar area", 4), table("t2", "High table 2", "Bar area", 4),
			table("t3", "Lounge 1", "Lounge", 6), table("t4", "Lounge 2", "Lounge", 6),
			room("r1", "VIP room", "Lounge", 10),
		}
	case "cafe":
		return []domain.StarterRow{
			table("t1", "Table 1", "Inside", 2), table("t2", "Table 2", "Inside", 2),
			table("t3", "Table 3", "Inside", 4), table("t4", "Table 4", "Terrace", 4),
			room("r1", "Meeting room", "Inside", 8),
		}
	case "hotel":
		return []domain.StarterRow{
			table("t1", "Table 1", "Restaurant", 2), table("t2", "Table 2", "Restaurant", 4),
			table("t3", "Table 3", "Restaurant", 4), table("t4", "Pool table 1", "Poolside", 4),
			room("r1", "Room 101", "First floor", 2), room("r2", "Room 102", "First floor", 2),
		}
	default:
		return []domain.StarterRow{
			table("t1", "Table 1", "Main hall", 2), table("t2", "Table 2", "Main hall", 2),
			table("t3", "Table 3", "Main hall", 4), table("t4", "Table 4", "Main hall", 4),
			table("t5", "Table 5", "Terrace", 6), room("r1", "Private room", "Main hall", 10),
		}
	}
}

// starterRows lists the suggestions of one kind for a type of venue.
func starterRows(kind domain.StarterKind, venueType string) []domain.StarterRow {
	switch kind {
	case domain.StarterStations:
		return starterStations(venueType)
	case domain.StarterTables:
		return starterTables(venueType)
	case domain.StarterMenuCategories:
		cats := starterCategories(venueType)
		rows := make([]domain.StarterRow, 0, len(cats))
		for _, c := range cats {
			rows = append(rows, domain.StarterRow{
				Key: c.key, Name: c.name, Description: c.description, StationKind: c.station, Items: c.dishes,
			})
		}
		return rows
	}
	return nil
}
