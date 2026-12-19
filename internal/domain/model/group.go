package model

// Group 策略组
type Group struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	Fixed   string   `json:"fixed,omitempty"`
	All     []string `json:"all"`
	History []Delay  `json:"history"`
}
