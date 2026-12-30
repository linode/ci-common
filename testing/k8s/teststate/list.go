package teststate

import (
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type listInternal interface {
	get() client.ObjectList
	opts() []client.ListOption
}

type List[T client.ObjectList] struct {
	client.ObjectList

	list    T
	options []client.ListOption
}

var _ listInternal = &List[client.ObjectList]{}

// NewList creates a new list for the given list object and list options.
func NewList[T client.ObjectList](list T, options ...client.ListOption) List[T] {
	return List[T]{
		ObjectList: list,
		list:       list,
		options:    options,
	}
}

func (lf List[T]) Get() T {
	return lf.list
}

func (lf List[T]) get() client.ObjectList {
	return lf.ObjectList
}

func (lf List[T]) opts() []client.ListOption {
	return lf.options
}
