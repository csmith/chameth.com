package weekly

type Data struct {
	Weeks []Week
}

type Week struct {
	Label    string
	Date     string
	Distance string
	Height   float64
	Y        float64
}
